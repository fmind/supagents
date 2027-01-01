package supagents_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/go-claims"
	"github.com/pelletier/go-toml/v2"
)

var modCompile = claims.Module{
	Title:       "Compilation & Lifecycle",
	Description: "End-to-end scaffolding, compilation, drift checking, listing, and cleanup across all bundled targets.",
}

func TestClaimInitBuildCheckCleanAllTargets(t *testing.T) {
	t.Parallel()
	modCompile.Test(t, claims.Spec{
		ID:          "COMP-ALL",
		Title:       "Default init scaffolds all bundled targets and compiles cleanly",
		Description: "Scaffolding without `--target` emits valid configurations for every bundled harness, including Codex and Vibe TOML, and passes strict check with zero drift.",
		Tags:        []string{"compile", "targets"},
		Requires:    []string{"ARCH-BOUNDARIES", "SEC-OWNER"},
	}, func(c *claims.C) {
		dir := c.TempDir()

		c.Step("Scaffold reviewer without --target", func() {
			res := runCLI(c, dir, nil, "init", "reviewer", "--scope", "project")
			if res.code != 0 {
				c.Fatalf("init exit %d: %s", res.code, res.stderr)
			}
		})

		c.Step("Build strictly and verify Codex and Vibe TOML parse", func() {
			res := runCLI(c, dir, nil, "build", "--scope", "project", "--strict")
			if res.code != 0 || !strings.Contains(res.stdout, "13 written") {
				c.Fatalf("build exit %d out=%q err=%q", res.code, res.stdout, res.stderr)
			}
			for _, tc := range []struct {
				path    string
				bodyKey string
			}{
				{filepath.Join(dir, ".codex", "agents", "reviewer.toml"), "developer_instructions"},
				{filepath.Join(dir, ".vibe", "agents", "reviewer.toml"), "instructions"},
			} {
				raw, err := os.ReadFile(tc.path)
				if err != nil {
					c.Fatalf("read %s: %v", tc.path, err)
				}
				var parsed map[string]any
				if err := toml.Unmarshal(raw, &parsed); err != nil {
					c.Fatalf("invalid TOML %s: %v", tc.path, err)
				}
				if parsed["name"] != "reviewer" {
					c.Fatalf("got %s name %v, want reviewer", tc.path, parsed["name"])
				}
				if _, ok := parsed[tc.bodyKey].(string); !ok {
					c.Fatalf("missing %s in %s", tc.bodyKey, tc.path)
				}
			}
			c.Record("targets", 13)
		})

		c.Step("Verify strict check reports 13 unchanged and 0 obsolete", func() {
			res := runCLI(c, dir, nil, "check", "--scope", "project", "--strict")
			if res.code != 0 || !strings.Contains(res.stdout, "13 unchanged, 0 obsolete") {
				c.Fatalf("check exit %d out=%q err=%q", res.code, res.stdout, res.stderr)
			}
		})

		c.Step("Delete source and clean orphaned outputs", func() {
			if err := os.Remove(filepath.Join(dir, ".agents", "supagents", "reviewer.md")); err != nil {
				c.Fatalf("remove source: %v", err)
			}
			dry := runCLI(c, dir, nil, "clean", "--scope", "project", "--dry-run")
			if dry.code != 0 || !strings.Contains(dry.stdout, "would remove") {
				c.Fatalf("dry clean exit %d out=%q err=%q", dry.code, dry.stdout, dry.stderr)
			}
			cl := runCLI(c, dir, nil, "clean", "--scope", "project")
			if cl.code != 0 || !strings.Contains(cl.stdout, "removed") {
				c.Fatalf("clean exit %d out=%q err=%q", cl.code, cl.stdout, cl.stderr)
			}
		})
	})
}

func TestClaimCheckDetectsDriftAndDiff(t *testing.T) {
	t.Parallel()
	modCompile.Test(t, claims.Spec{
		ID:          "COMP-DRIFT",
		Title:       "Check detects missing, modified, and obsolete outputs without writing",
		Description: "Running `check --strict --diff` fails with exit 1 and prints unified diffs while leaving disk untouched.",
		Tags:        []string{"check", "diff"},
		Requires:    []string{"COMP-ALL"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		writeClaimFile(c, filepath.Join(dir, ".agents", "supagents", "agent.md"),
			"---\nname: agent\ndescription: Test agent\nCLAUDE: {}\nCOPILOT: {}\n---\nInspect files.\n")
		if res := runCLI(c, dir, nil, "build", "--scope", "project"); res.code != 0 {
			c.Fatalf("build exit %d: %s", res.code, res.stderr)
		}

		claudeOut := filepath.Join(dir, ".claude", "agents", "agent.md")
		copilotOut := filepath.Join(dir, ".github", "agents", "agent.agent.md")
		orphan := filepath.Join(dir, ".github", "agents", "retired.agent.md")

		data, err := os.ReadFile(claudeOut)
		if err != nil {
			c.Fatalf("read claude output: %v", err)
		}
		writeClaimFile(c, claudeOut, string(data)+"Local edit.\n")
		copData, err := os.ReadFile(copilotOut)
		if err != nil {
			c.Fatalf("read copilot output: %v", err)
		}
		writeClaimFile(c, orphan, string(copData))
		if err := os.Remove(copilotOut); err != nil {
			c.Fatalf("remove copilot output: %v", err)
		}

		res := runCLI(c, dir, nil, "check", "--scope", "project", "--strict", "--diff")
		if res.code != 1 {
			c.Fatalf("expected exit 1 on drift, got %d", res.code)
		}
		if !strings.Contains(res.stdout, "-Local edit.") || !strings.Contains(res.stdout, "+++ /dev/null") {
			c.Fatalf("missing expected diff lines:\n%s", res.stdout)
		}
		if _, err := os.Stat(copilotOut); !os.IsNotExist(err) {
			c.Fatalf("check must not recreate missing files")
		}
	})
}

func TestClaimCustomConfigAndChezmoiLayout(t *testing.T) {
	t.Parallel()
	modCompile.Test(t, claims.Spec{
		ID:          "COMP-CFG",
		Title:       "Custom config and source directory redirect outputs cleanly",
		Description: "Supports chezmoi-style source and output directories via `--config` and `--source-dir` without touching default paths.",
		Tags:        []string{"config", "chezmoi"},
		Requires:    []string{"COMP-ALL", "SEC-SCOPE"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		cfg := filepath.Join(dir, "supagents.yaml")
		writeClaimFile(c, cfg, "targets:\n  CODEX:\n    project_path: dot_codex/agents\n")
		srcDir := filepath.Join(dir, "dot_agents", "supagents")
		writeClaimFile(c, filepath.Join(srcDir, "reviewer.md"),
			"---\nname: reviewer\ndescription: Review\nCODEX: {}\n---\nReview carefully.\n")

		res := runCLI(c, dir, nil, "build", "--scope", "project", "--source-dir", srcDir, "--config", cfg)
		if res.code != 0 {
			c.Fatalf("build exit %d: %s", res.code, res.stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, "dot_codex", "agents", "reviewer.toml")); err != nil {
			c.Fatalf("expected redirected codex output: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".codex")); !os.IsNotExist(err) {
			c.Fatalf("default .codex must not be created")
		}
	})
}
