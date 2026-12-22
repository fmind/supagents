package checkhosts_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/supagents/v3/internal/checkhosts"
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
