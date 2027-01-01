package supagents_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fmind/go-claims"
)

var modPartials = claims.Module{
	Title:       "Partial Inheritance",
	Description: "Deduplicated post-order DAG inheritance for _*.md partials, {{BODY}} slots, and opt-outs.",
}

func TestClaimPartialDiamondAndOptOut(t *testing.T) {
	t.Parallel()
	modPartials.Test(t, claims.Spec{
		ID:          "PART-DAG",
		Title:       "Diamond partial inheritance deduplicates ancestors and honors opt-outs",
		Description: "Multiple parents extending a shared base merge once in post-order, preserve `{{BODY}}` slots, and respect explicit `TARGET: false` opt-outs.",
		Tags:        []string{"partials", "inheritance"},
		Requires:    []string{"SEC-ALIAS"},
	}, func(c *claims.C) {
		dir := c.TempDir()
		srcDir := filepath.Join(dir, ".agents", "supagents")
		writeClaimFile(c, filepath.Join(srcDir, "_common.md"),
			"---\nCLAUDE:\n  APPEND_BODY: Shared note.\nCODEX: {}\n---\n{{BODY}}\n\n## Footer\nEnd.\n")
		writeClaimFile(c, filepath.Join(srcDir, "_a.md"),
			"---\nextends: _common\nCLAUDE:\n  maxTurns: 10\nCODEX: false\n---\n## A\n{{BODY}}\n")
		writeClaimFile(c, filepath.Join(srcDir, "_b.md"),
			"---\nextends: _common\nCLAUDE:\n  maxTurns: 25\n---\n## B\n")
		writeClaimFile(c, filepath.Join(srcDir, "leaf.md"),
			"---\nextends: [_a, _b]\nname: leaf\ndescription: Leaf agent\n---\nMain instructions.\n")

		res := runCLI(c, dir, nil, "build", "--scope", "project", "--strict")
		if res.code != 0 {
			c.Fatalf("build exit %d: %s", res.code, res.stderr)
		}
		claude, err := os.ReadFile(filepath.Join(dir, ".claude", "agents", "leaf.md"))
		if err != nil {
			c.Fatalf("read claude output: %v", err)
		}
		text := string(claude)
		if !strings.Contains(text, "maxTurns: 25") || strings.Count(text, "## Footer") != 1 || strings.Count(text, "Shared note.") != 1 {
			c.Fatalf("unexpected merged output:\n%s", text)
		}
		if _, err := os.Stat(filepath.Join(dir, ".codex", "agents", "leaf.toml")); !os.IsNotExist(err) {
			c.Fatalf("expected CODEX opt-out to suppress output")
		}
		if _, err := os.Stat(filepath.Join(dir, ".claude", "agents", "_common.md")); !os.IsNotExist(err) {
			c.Fatalf("partials must never emit outputs")
		}
	})
}

func TestClaimPartialCycleAndSymlinkFailClosed(t *testing.T) {
	t.Parallel()
	modPartials.Test(t, claims.Spec{
		ID:          "PART-FAIL",
		Title:       "Cyclic and symlinked partials fail closed before any writes",
		Description: "Invalid partial graphs and symlinked `_*.md` files abort compilation cleanly with exit code 1.",
		Tags:        []string{"partials", "security"},
		Requires:    []string{"PART-DAG", "SEC-SCOPE"},
	}, func(c *claims.C) {
		c.Step("Reject cyclic partial inheritance before writing outputs", func() {
			dir := c.TempDir()
			srcDir := filepath.Join(dir, ".agents", "supagents")
			writeClaimFile(c, filepath.Join(srcDir, "_a.md"), "---\nextends: _b\n---\n")
			writeClaimFile(c, filepath.Join(srcDir, "_b.md"), "---\nextends: _a\n---\n")
			writeClaimFile(c, filepath.Join(srcDir, "leaf.md"), "---\nextends: _a\nCLAUDE: {}\n---\nBody.\n")

			res := runCLI(c, dir, nil, "build", "--scope", "project", "--strict")
			if res.code != 1 || !strings.Contains(res.stderr, "cyclic partial inheritance") {
				c.Fatalf("cycle got exit %d err=%q", res.code, res.stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, ".claude")); !os.IsNotExist(err) {
				c.Fatalf("cyclic partial must not write outputs")
			}
		})

		c.Step("Reject symlinked partial before writing outputs", func() {
			dir := c.TempDir()
			srcDir := filepath.Join(dir, ".agents", "supagents")
			target := filepath.Join(dir, "shared.md")
			writeClaimFile(c, target, "---\nCLAUDE: {}\n---\nShared.\n")
			writeClaimFile(c, filepath.Join(srcDir, "leaf.md"), "---\nextends: _link\n---\nBody.\n")
			symlinkOrSkip(c, target, filepath.Join(srcDir, "_link.md"))

			res := runCLI(c, dir, nil, "build", "--scope", "project", "--strict")
			if res.code != 1 || !strings.Contains(res.stderr, "symlinked partial") {
				c.Fatalf("symlink got exit %d err=%q", res.code, res.stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, ".claude")); !os.IsNotExist(err) {
				c.Fatalf("symlinked partial must not write outputs")
			}
		})
	})
}
