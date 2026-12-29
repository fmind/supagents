package checkhosts_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fmind/supagents/v5/internal/checkhosts"
)

func TestProbeEmptyPathReportsUnavailable(t *testing.T) {
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)
	example := filepath.Join("..", "..", "examples", "reviewer.md")

	var out bytes.Buffer
	ok, err := checkhosts.Probe(t.Context(), example, &out)
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if !ok {
		t.Fatal("expected Probe to pass when no hosts are installed")
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 13 {
		t.Fatalf("got %d JSON lines, want 13", len(lines))
	}
	for _, line := range lines {
		var rec checkhosts.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		if !rec.Compiled || rec.Version != "unavailable" || rec.Discovery != "not tested" {
			t.Fatalf("unexpected record: %+v", rec)
		}
	}
}

func TestProbeMissingReviewerNameFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.md")
	if err := os.WriteFile(bad, []byte("---\nname: other\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := checkhosts.Probe(t.Context(), bad, &out); err == nil {
		t.Fatal("expected error when name: reviewer is missing")
	}
}

func TestProbeHandlesCRLFAndCanceledContext(t *testing.T) {
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)

	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "reviewer.md"))
	if err != nil {
		t.Fatal(err)
	}
	crlfPath := filepath.Join(t.TempDir(), "reviewer-crlf.md")
	crlf := strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n", "\r\n")
	if err := os.WriteFile(crlfPath, []byte(crlf), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	ok, err := checkhosts.Probe(t.Context(), crlfPath, &out)
	if err != nil || !ok {
		t.Fatalf("Probe(CRLF) = (%v, %v), want (true, nil)", ok, err)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	var canceledOut bytes.Buffer
	if _, err := checkhosts.Probe(canceled, crlfPath, &canceledOut); !errors.Is(err, context.Canceled) {
		t.Fatalf("Probe(canceled) err = %v, want context.Canceled", err)
	}
	if canceledOut.Len() != 0 {
		t.Fatalf("Probe(canceled) wrote unexpected output: %q", canceledOut.String())
	}
}

func writeHostStub(t *testing.T, dir, name, unixScript, winScript string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, name+".cmd")
		if err := os.WriteFile(p, []byte(winScript), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+unixScript), 0o700); err != nil {
		t.Fatal(err)
	}
}

func parseRecords(t *testing.T, raw string) map[string]checkhosts.Record {
	t.Helper()
	out := make(map[string]checkhosts.Record)
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		var rec checkhosts.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("invalid JSON line %q: %v", line, err)
		}
		out[rec.Target] = rec
	}
	return out
}

func TestProbeWithStubExecutables(t *testing.T) {
	binDir := t.TempDir()
	// AGY: verifies disposable HOME has the compiled global profile.
	writeHostStub(t, binDir, "agy",
		"if [ \"$1\" = \"--version\" ]; then echo \"agy 1.0.0\"; exit 0; fi\n"+
			"if [ -f \"$HOME/.gemini/config/agents/supagents-compatibility-reviewer.md\" ]; then echo \"supagents-compatibility-reviewer\"; exit 0; fi\n"+
			"exit 1\n",
		"@echo off\r\nif \"%1\"==\"--version\" (echo agy 1.0.0 & exit /b 0)\r\nif exist \"%USERPROFILE%\\.gemini\\config\\agents\\supagents-compatibility-reviewer.md\" (echo supagents-compatibility-reviewer & exit /b 0)\r\nexit /b 1\r\n",
	)
	// CLAUDE: version-only host, verifies secret env vars are scrubbed, CRLF \r is stripped, and control chars escaped.
	writeHostStub(t, binDir, "claude",
		"if [ -n \"$ANTHROPIC_API_KEY\" ] || [ -n \"$GH_TOKEN\" ]; then echo \"leaked\"; exit 2; fi\n"+
			"printf 'claude 2.0.0 \\033[31m\\r\\nsecond line\\r\\n'\n",
		"@echo off\r\nif defined ANTHROPIC_API_KEY exit /b 2\r\nif defined GH_TOKEN exit /b 2\r\necho claude 2.0.0\r\n",
	)
	// GROK: discovery passes.
	writeHostStub(t, binDir, "grok",
		"if [ \"$1\" = \"--version\" ]; then echo \"grok 0.9.0\"; exit 0; fi\n"+
			"echo \"{\\\"agents\\\":[\\\"supagents-compatibility-reviewer\\\"]}\"\n",
		"@echo off\r\nif \"%1\"==\"--version\" (echo grok 0.9.0 & exit /b 0)\r\necho supagents-compatibility-reviewer\r\n",
	)
	// OPENCODE: discovery omits synthetic reviewer -> fails.
	writeHostStub(t, binDir, "opencode",
		"if [ \"$1\" = \"--version\" ]; then echo \"opencode 0.5.0\"; exit 0; fi\n"+
			"echo \"other-agent\"\n",
		"@echo off\r\nif \"%1\"==\"--version\" (echo opencode 0.5.0 & exit /b 0)\r\necho other-agent\r\n",
	)
	// CODEX: version fails with exit status 1 -> probe_error recorded.
	writeHostStub(t, binDir, "codex",
		"exit 1\n",
		"@echo off\r\nexit /b 1\r\n",
	)
	// VIBE inside mise/shims path: unconfigured shim ignored cleanly.
	miseShimDir := filepath.Join(binDir, "mise", "shims")
	if err := os.MkdirAll(miseShimDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeHostStub(t, miseShimDir, "vibe",
		"echo \"mise ERROR No version is set for shim: vibe\" >&2\nexit 1\n",
		"@echo off\r\necho mise ERROR No version is set for shim: vibe 1>&2\r\nexit /b 1\r\n",
	)

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+miseShimDir)
	t.Setenv("ANTHROPIC_API_KEY", "sk-test-secret")
	t.Setenv("GH_TOKEN", "ghp-test-secret")
	example := filepath.Join("..", "..", "examples", "reviewer.md")

	var out bytes.Buffer
	ok, err := checkhosts.Probe(t.Context(), example, &out)
	if err != nil {
		t.Fatalf("Probe error: %v", err)
	}
	if ok {
		t.Fatal("expected ok=false when opencode fails discovery and codex fails --version")
	}
	recs := parseRecords(t, out.String())
	if recs["AGY"].Version != "agy 1.0.0" || recs["AGY"].Discovery != "passed" || recs["AGY"].Scope != "global" {
		t.Fatalf("unexpected AGY record: %+v", recs["AGY"])
	}
	if !strings.HasPrefix(recs["CLAUDE"].Version, "claude 2.0.0") || strings.Contains(recs["CLAUDE"].Version, "\x1b") || strings.Contains(recs["CLAUDE"].Version, `\u000D`) || recs["CLAUDE"].Discovery != "not tested" {
		t.Fatalf("unexpected CLAUDE record: %+v", recs["CLAUDE"])
	}
	if recs["GROK"].Discovery != "passed" {
		t.Fatalf("unexpected GROK record: %+v", recs["GROK"])
	}
	if recs["OPENCODE"].Discovery != "failed" {
		t.Fatalf("unexpected OPENCODE record: %+v", recs["OPENCODE"])
	}
	if recs["CODEX"].ProbeError != "exit status 1" {
		t.Fatalf("unexpected CODEX record: %+v", recs["CODEX"])
	}
	if recs["VIBE"].Version != "unavailable" || recs["VIBE"].ProbeError != "" {
		t.Fatalf("unconfigured mise shim should stay unavailable with no probe_error: %+v", recs["VIBE"])
	}
}
