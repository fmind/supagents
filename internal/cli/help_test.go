package cli_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/supagents/v6/internal/cli"
)

var updateSnapshots = flag.Bool("update", false, "rewrite golden CLI help snapshots")

func TestCLIHelpSnapshots(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "80")

	cases := []struct {
		name string
		args []string
	}{
		{"root", []string{"supagents", "--help"}},
		{"build", []string{"supagents", "build", "--help"}},
		{"check", []string{"supagents", "check", "--help"}},
		{"clean", []string{"supagents", "clean", "--help"}},
		{"init", []string{"supagents", "init", "--help"}},
		{"list", []string{"supagents", "list", "--help"}},
	}

	for _, tc := range cases { //nolint:paralleltest // parent calls t.Setenv for deterministic help output
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cli.Run(t.Context(), tc.args, strings.NewReader(""), &out, &errBuf, "6.0.0")
			if code != 0 || errBuf.Len() != 0 {
				t.Fatalf("%v got (code=%d, stderr=%q), want exit 0 with empty stderr", tc.args, code, errBuf.String())
			}
			got := out.String()
			goldenPath := filepath.Join("testdata", "help", tc.name+".txt")
			if *updateSnapshots {
				if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goldenPath, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			wantBytes, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("missing snapshot %s (run with -update): %v", goldenPath, err)
			}
			want := string(wantBytes)
			if got != want {
				t.Fatalf("help snapshot mismatch for %s:\n--- want ---\n%s\n--- got ---\n%s", tc.name, want, got)
			}
		})
	}
}
