package supagents_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fmind/go-claims"
	"github.com/fmind/go-claims/packages"

	supagents "github.com/fmind/supagents/v7"
)

var modArchitecture = claims.Module{
	Title:       "Architecture",
	Description: "System boundaries, offline package layers, and confined workspace storage.",
}

var sysSupagents = claims.System{
	Group: "system",
	Name:  "supagents",
}

var (
	cliBoundary     = sysSupagents.Inbound("CLI", "Developer / CI", "CLI")
	sdkBoundary     = sysSupagents.Inbound("Go SDK", "Go Embedder", "Compile / Workspace")
	storageBoundary = sysSupagents.Store("Workspace Storage", "Project / Global Dirs", "os.Root")
)

func parseCLICommands(helpOut string) []string {
	var cmds []string
	inCommands := false
	for line := range strings.SplitSeq(helpOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inCommands {
			if trimmed == "COMMANDS:" {
				inCommands = true
			}
			continue
		}
		if trimmed == "" {
			break
		}
		fields := strings.Fields(trimmed)
		if len(fields) > 0 {
			name := strings.TrimSuffix(fields[0], ",")
			if name != "help" && name != "h" {
				cmds = append(cmds, name)
			}
		}
	}
	return cmds
}

func TestClaimPackageLayers(t *testing.T) {
	t.Parallel()

	modArchitecture.Test(t, claims.Spec{
		ID:          "ARCH-LAYERS",
		Title:       "Packages follow a one-way offline layer DAG",
		Description: "All production packages stay acyclic from `cmd/supagents` down to `internal/frontmatter` and `internal/fsutil`, keeping the root SDK and core internals transitively free of `os/exec` and `net/http`.",
		Tags:        []string{"architecture"},
	}, func(c *claims.C) {
		packages.Check(c, packages.Spec{
			Group: "packages",
			Title: "Package Architecture",
			ForbidDeps: []packages.EdgeRule{
				{From: ".", To: "os/exec"},
				{From: ".", To: "net/http"},
				{From: "internal/frontmatter", To: "os/exec"},
				{From: "internal/fsutil", To: "os/exec"},
			},
			Layers: []packages.Layer{
				{Level: 4, Name: "CLI Entrypoint", Packages: []string{"cmd/supagents"}},
				{Level: 3, Name: "CLI and Host Probes", Packages: []string{"internal/cli", "internal/hosts"}},
				{Level: 2, Name: "Public Compiler SDK", Packages: []string{"."}},
				{Level: 1, Name: "Targets, Render, and Sources", Packages: []string{"internal/targets", "internal/render", "internal/sources"}},
				{Level: 0, Name: "Frontmatter and Filesystem", Packages: []string{"internal/frontmatter", "internal/fsutil"}},
			},
		})
	})
}

func TestClaimSystemBoundaries(t *testing.T) {
	t.Parallel()

	modArchitecture.Test(t, claims.Spec{
		ID:          "ARCH-BOUNDARIES",
		Title:       "CLI, Go SDK, and storage boundaries enforce contracts",
		Description: "Inbound CLI and Go SDK surfaces and confined `os.Root` workspace storage are verified through live accept and reject proofs.",
		Tags:        []string{"architecture", "cli", "sdk"},
		Requires:    []string{"ARCH-LAYERS"},
	}, func(c *claims.C) {
		cliBoundary.Discover(c,
			func() ([]string, error) {
				res := runCLI(c, c.TempDir(), nil, "--help")
				if res.code != 0 {
					return nil, fmt.Errorf("help exit %d: %s", res.code, res.stderr)
				}
				cmds := parseCLICommands(res.stdout)
				if len(cmds) == 0 {
					return nil, fmt.Errorf("no commands parsed from help output: %q", res.stdout)
				}
				return cmds, nil
			},
			claims.Accept("prints version cleanly without disk writes", func() {
				res := runCLI(c, c.TempDir(), nil, "--version")
				if res.code != 0 || !strings.HasPrefix(strings.TrimSpace(res.stdout), "supagents version ") {
					c.Fatalf("version exit %d out=%q", res.code, res.stdout)
				}
			}),
			claims.Reject("unknown command exits with usage code 2", func() {
				res := runCLI(c, c.TempDir(), nil, "nonexistent")
				if res.code != 2 || !strings.Contains(res.stderr, "unknown command") {
					c.Fatalf("expected exit 2 unknown command, got code=%d err=%q", res.code, res.stderr)
				}
			}),
		)

		sdkBoundary.Verify(c,
			claims.AcceptErr("compiles sources and partials purely in memory", func() error {
				fsys := fstest.MapFS{
					"_base.md":    &fstest.MapFile{Data: []byte("---\nCLAUDE:\n  model: inherit\n---\n{{BODY}}\n")},
					"reviewer.md": &fstest.MapFile{Data: []byte("---\nextends: _base\nname: reviewer\ndescription: Review\n---\nCheck diffs.\n")},
				}
				report, err := supagents.Compile(fsys, nil, "claude")
				if err != nil {
					return err
				}
				if !report.OK(true) || len(report.Plans) != 1 {
					return fmt.Errorf("unexpected compile report: %+v", report)
				}
				return nil
			}),
			claims.RejectErr("rejects unknown target filter", func() error {
				_, err := supagents.Compile(fstest.MapFS{}, nil, "NO_SUCH")
				return err
			}, supagents.ErrUnknownTarget),
		)

		storageBoundary.Verify(c,
			claims.AcceptErr("writes and checks confined outputs atomically", func() error {
				dir := c.TempDir()
				writeClaimFile(c, filepath.Join(dir, ".agents", "supagents", "agent.md"),
					"---\nname: agent\ndescription: Test\nCLAUDE: {}\n---\nInspect files.\n")
				ws := supagents.Workspace{Scope: supagents.ScopeProject, CWD: dir}
				built, err := ws.Build(c.Context(), supagents.BuildOptions{Strict: true})
				if err != nil {
					return err
				}
				if !built.OK(true) || len(built.Written) != 1 {
					return fmt.Errorf("unexpected build result: %+v", built)
				}
				checked, err := ws.Check(c.Context())
				if err != nil {
					return err
				}
				if !checked.OK(true) {
					return fmt.Errorf("check failed after build: %+v", checked)
				}
				return nil
			}),
			claims.Reject("refuses unowned file overwrite", func() {
				dir := c.TempDir()
				writeClaimFile(c, filepath.Join(dir, ".agents", "supagents", "agent.md"),
					"---\nname: agent\nCLAUDE: {}\n---\nInspect.\n")
				writeClaimFile(c, filepath.Join(dir, ".claude", "agents", "agent.md"), "Handwritten.\n")
				ws := supagents.Workspace{Scope: supagents.ScopeProject, CWD: dir}
				built, err := ws.Build(c.Context(), supagents.BuildOptions{})
				if err != nil || built.OK(false) || len(built.FatalErrors) == 0 {
					c.Fatalf("expected ownership refusal, got err=%v res=%+v", err, built)
				}
				raw, _ := os.ReadFile(filepath.Join(dir, ".claude", "agents", "agent.md"))
				if string(raw) != "Handwritten.\n" {
					c.Fatalf("handwritten file modified: %q", string(raw))
				}
			}),
		)
	})
}
