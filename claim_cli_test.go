package supagents_test

import (
	"encoding/json/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/go-claims"
)

var modCLI = claims.Module{
	Slug:        "cli",
	Title:       "CLI Contract",
	Description: "Help, version, exit codes, JSON envelopes, environment overrides, and color controls.",
}

func TestClaimCLIExitCodesAndHelp(t *testing.T) {
	t.Parallel()
	modCLI.Test(t, claims.Spec{
		ID:          "CLI-EXIT",
		Title:       "CLI honors side-effect-free help, version, and POSIX exit codes",
		Description: "Bare invocations and invalid flags exit 2; --help and --version exit 0 without touching disk.",
		Tags:        []string{"cli", "exit-codes"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		if res := runCLI(c, dir, nil); res.code != 2 || res.stdout != "" {
			c.Fatalf("bare got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "--version"); res.code != 0 || !strings.HasPrefix(strings.TrimSpace(res.stdout), "supagents ") {
			c.Fatalf("version got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "--help"); res.code != 0 || !strings.Contains(res.stdout, "build") {
			c.Fatalf("help got code=%d out=%q", res.code, res.stdout)
		}
		if res := runCLI(c, dir, nil, "build", "--project", "--global"); res.code != 2 {
			c.Fatalf("conflicting scope exit %d, want 2", res.code)
		}
	})
}

func TestClaimCLIJSONAndEnvOverrides(t *testing.T) {
	t.Parallel()
	modCLI.Test(t, claims.Spec{
		ID:          "CLI-JSON",
		Title:       "Commands emit schema-stable JSON envelopes and honor SUPAGENTS_* env vars",
		Description: "Supports --json output across commands and picks up SUPAGENTS_CONFIG and SUPAGENTS_SOURCE_DIR.",
		Tags:        []string{"cli", "json", "env"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		cfg := filepath.Join(dir, "custom.yaml")
		srcDir := filepath.Join(dir, "sources")
		writeClaimFile(c, cfg, "targets:\n  CLAUDE:\n    project_path: custom_claude\n")
		writeClaimFile(c, filepath.Join(srcDir, "agent.md"), "---\nname: agent\nCLAUDE: {}\n---\nBody.\n")

		env := []string{
			"SUPAGENTS_CONFIG=" + cfg,
			"SUPAGENTS_SOURCE_DIR=" + srcDir,
		}
		res := runCLI(c, dir, env, "build", "--project", "--strict", "--json")
		if res.code != 0 {
			c.Fatalf("build exit %d: %s", res.code, res.stderr)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(res.stdout), &payload); err != nil {
			c.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
		}
		if ok, _ := payload["ok"].(bool); !ok || payload["command"] != "build" || payload["scope"] != "project" {
			c.Fatalf("unexpected envelope: %+v", payload)
		}
		written, _ := payload["written"].([]any)
		first, _ := written[0].(string)
		if len(written) != 1 || !strings.Contains(first, "custom_claude") {
			c.Fatalf("env override ignored: %+v", written)
		}
	})
}
