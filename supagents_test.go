package supagents_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/pelletier/go-toml/v2"

	supagents "github.com/fmind/supagents/v3"
	"github.com/fmind/supagents/v3/internal/render"
)

func writeSrc(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuildCheckCleanLifecycle(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	body := "Review \"quotes\", \\paths, Unicode café."
	writeSrc(t, srcDir, "reviewer.md",
		"---\nname: reviewer\ndescription: Review changes\nAGY:\n  subagent: true\nCLAUDE:\n  model: inherit\nCODEX:\n  sandbox_mode: read-only\n  APPEND_BODY: Report evidence.\n---\n"+body+"\n",
	)

	built := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, Strict: true})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || built.WarningCount() > 0 {
		t.Fatalf("unexpected build issues: %+v", built)
	}
	if len(built.Written) != 3 {
		t.Fatalf("written = %d, want 3", len(built.Written))
	}

	rawToml, err := os.ReadFile(filepath.Join(cwd, ".codex", "agents", "reviewer.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := toml.Unmarshal(rawToml, &parsed); err != nil {
		t.Fatalf("invalid emitted TOML:\n%s\nerr=%v", rawToml, err)
	}
	if got := parsed["developer_instructions"]; got != body+"\n\nReport evidence.\n" {
		t.Fatalf("developer_instructions = %q", got)
	}

	checked := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if len(checked.Written) != 0 || len(checked.SkippedUnchanged) != 3 || len(checked.Orphans) != 0 {
		t.Fatalf("unexpected check summary: %+v", checked)
	}

	if err := os.Remove(filepath.Join(srcDir, "reviewer.md")); err != nil {
		t.Fatal(err)
	}
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if clean.HasBlockers() || len(clean.Orphans) != 3 {
		t.Fatalf("unexpected clean plan: %+v", clean)
	}
	for _, orphan := range clean.Orphans {
		if err := supagents.UnlinkOrphan(orphan); err != nil {
			t.Fatalf("UnlinkOrphan(%s): %v", orphan, err)
		}
	}
}

func TestInvalidCodexAndUnownedOutputsFailClosed(t *testing.T) {
	t.Parallel()
	cases := []string{
		"description: test\nCODEX: {}",
		"name: test\nCODEX: {}",
		"name: []\ndescription: test\nCODEX: {}",
		"name: test\ndescription: test\nCODEX:\n  developer_instructions: override",
		"name: test\ndescription: test\nCODEX:\n  model: null",
	}
	for _, fields := range cases {
		cwd := t.TempDir()
		writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "a.md", "---\n"+fields+"\nCLAUDE: {}\n---\nBody.\n")
		res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
		if res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("fields %q should fail without writes: %+v", fields, res)
		}
	}

	for _, kind := range []string{"handwritten", "binary", "directory", "symlink"} {
		cwd := t.TempDir()
		src := writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "a.md", "---\nCLAUDE: {}\nGROK: {}\n---\nBody.\n")
		out := filepath.Join(cwd, ".grok", "agents", "a.md")
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "handwritten":
			_ = os.WriteFile(out, []byte("handwritten"), 0o600)
		case "binary":
			_ = os.WriteFile(out, []byte{0xff, 0xfe}, 0o600)
		case "directory":
			_ = os.Mkdir(out, 0o700)
		case "symlink":
			_ = os.Symlink(src, out)
		}
		res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
		if len(res.FatalErrors) == 0 || len(res.Written) != 0 {
			t.Fatalf("kind %s should fail before writes: %+v", kind, res)
		}
	}
}

func TestSymlinkFIFOAndProtectedOutputRefused(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX FIFOs and symlinks")
	}
	cwd := t.TempDir()
	fifo := filepath.Join(cwd, "pipe.md")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fifo, filepath.Join(srcDir, "agent.md")); err != nil {
		t.Fatal(err)
	}
	res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if len(res.FatalErrors) == 0 || !strings.Contains(res.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected FIFO rejection, got %+v", res.FatalErrors)
	}

	cwd2 := t.TempDir()
	writeSrc(t, filepath.Join(cwd2, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../.git/agent.md\n---\nBody.\n")
	res2 := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd2, AllowCustomOutput: true})
	if res2.ErrorCount() == 0 || len(res2.Written) != 0 {
		t.Fatalf("expected protected dir rejection, got %+v", res2)
	}
}

func TestOutputDirectiveAndDanglingSymlinkBoundaries(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}

	// Escaping OUTPUT rejected with and without AllowCustomOutput.
	base := t.TempDir()
	cwd := filepath.Join(base, "repo")
	writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../../outside.md\n---\nBody.\n")
	for _, allow := range []bool{false, true} {
		res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: allow})
		if res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("escaping OUTPUT (allow=%v) must fail without writes: %+v", allow, res)
		}
	}

	// In-scope custom OUTPUT requires AllowCustomOutput.
	cwdCustom := t.TempDir()
	writeSrc(t, filepath.Join(cwdCustom, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../custom/agent.md\n---\nBody.\n")
	denied := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: false})
	if denied.ErrorCount() == 0 || len(denied.Written) != 0 {
		t.Fatalf("in-scope custom OUTPUT without AllowCustomOutput must fail: %+v", denied)
	}
	allowed := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: true})
	if len(allowed.FatalErrors) > 0 || allowed.ErrorCount() > 0 || len(allowed.Written) != 1 {
		t.Fatalf("in-scope custom OUTPUT with AllowCustomOutput must succeed: %+v", allowed)
	}

	// Dangling symlink output dir escaping scope fails closed before sibling writes (AGY).
	baseDangling := t.TempDir()
	repo := filepath.Join(baseDangling, "repo")
	outsideMissing := filepath.Join(baseDangling, "outside", "missing")
	writeSrc(t, filepath.Join(repo, ".agents", "supagents"), "agent.md", "---\nAGY: {}\nCLAUDE: {}\n---\nBody.\n")
	if err := os.MkdirAll(filepath.Join(repo, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideMissing, filepath.Join(repo, ".claude", "agents")); err != nil {
		t.Fatal(err)
	}
	danglingRes := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: repo})
	if danglingRes.ErrorCount() == 0 && len(danglingRes.FatalErrors) == 0 {
		t.Fatalf("dangling symlink output dir must fail closed: %+v", danglingRes)
	}
	if len(danglingRes.Written) != 0 {
		t.Fatalf("dangling symlink output dir must not write sibling targets: %+v", danglingRes.Written)
	}
}

func TestInitSourceDefaultsAndSymlinkRefusal(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	res := supagents.InitSource(supagents.InitOptions{
		Stem:   "true",
		Scope:  supagents.ScopeProject,
		Config: supagents.DefaultConfig(),
		CWD:    cwd,
	})
	if res.Err != nil {
		t.Fatalf("InitSource(true): %v", res.Err)
	}
	built := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, Strict: true})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || built.WarningCount() > 0 || len(built.Written) != 13 {
		t.Fatalf("expected clean 13-target build, got %+v", built)
	}

	linkDir := t.TempDir()
	outside := filepath.Join(linkDir, "outside.md")
	_ = os.WriteFile(outside, []byte("keep"), 0o600)
	_ = os.Symlink(outside, filepath.Join(linkDir, "reviewer.md"))
	bad := supagents.InitSource(supagents.InitOptions{
		Stem:      "reviewer",
		Scope:     supagents.ScopeProject,
		Config:    supagents.DefaultConfig(),
		CWD:       cwd,
		SourceDir: linkDir,
		Force:     true,
	})
	if bad.Err == nil || !strings.Contains(bad.Err.Error(), "symlink") {
		t.Fatalf("expected symlink refusal, got %+v", bad)
	}
}

func TestOverlappingSourcePreservedDuringClean(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	srcDir := filepath.Join(cwd, "inputs")
	marker, err := render.MarkerLine("old.md")
	if err != nil {
		t.Fatal(err)
	}
	srcPath := writeSrc(t, srcDir, "reviewer.md", "---\n"+marker+"\nname: reviewer\ndescription: d\nCODEX: {}\n---\nReview.\n")
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"CLAUDE": {GlobalPath: "~/.claude/agents", ProjectPath: "inputs", FilenameSuffix: ".md", Format: supagents.FormatMarkdown, BodyKey: "developer_instructions"},
		"CODEX":  {GlobalPath: "~/.codex/agents", ProjectPath: ".codex/agents", FilenameSuffix: ".toml", Format: supagents.FormatTOML, BodyKey: "developer_instructions"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir})
	if len(res.FatalErrors) > 0 || len(res.Written) != 1 {
		t.Fatalf("unexpected build: %+v", res)
	}
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir})
	if clean.HasBlockers() || len(clean.Orphans) != 0 {
		t.Fatalf("marked source must not be reported as orphan: %+v", clean)
	}
	if _, err := os.Stat(srcPath); err != nil {
		t.Fatalf("source missing: %v", err)
	}
}

func TestDirectNonRegularSourcesFailClosed(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX FIFOs")
	}
	cwdFIFO := t.TempDir()
	srcFIFO := filepath.Join(cwdFIFO, ".agents", "supagents")
	if err := os.MkdirAll(srcFIFO, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(srcFIFO, "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	resFIFO := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdFIFO})
	if len(resFIFO.FatalErrors) == 0 || !strings.Contains(resFIFO.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected direct FIFO rejection, got %+v", resFIFO.FatalErrors)
	}

	cwdDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwdDir, ".agents", "supagents", "folder.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	resDir := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdDir})
	if len(resDir.FatalErrors) == 0 || !strings.Contains(resDir.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected .md directory rejection, got %+v", resDir.FatalErrors)
	}
}

func TestPublicAPITargetMaps(t *testing.T) {
	t.Parallel()
	cfg, err := supagents.NewConfig(supagents.DefaultTargets(), map[string]bool{"CLAUDE": false, "CODEX": true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IsExplicitProject("CLAUDE") {
		t.Fatal("false explicitProject entry must not mark CLAUDE explicit")
	}
	if !cfg.IsExplicitProject("CODEX") {
		t.Fatal("true explicitProject entry must mark CODEX explicit")
	}

	cwd := t.TempDir()
	initRes := supagents.InitSource(supagents.InitOptions{
		Stem:    "reviewer",
		Scope:   supagents.ScopeProject,
		Config:  supagents.DefaultConfig(),
		CWD:     cwd,
		Targets: map[string]bool{"claude": true, "codex": false},
	})
	if initRes.Err != nil {
		t.Fatalf("InitSource failed: %v", initRes.Err)
	}
	if len(initRes.Targets) != 1 || initRes.Targets[0] != "CLAUDE" {
		t.Fatalf("InitSource targets = %v, want [CLAUDE]", initRes.Targets)
	}

	built := supagents.Build(supagents.Options{
		Scope:   supagents.ScopeProject,
		CWD:     cwd,
		Targets: map[string]bool{"claude": true, "codex": false},
	})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 1 {
		t.Fatalf("expected 1 write for lowercase target filter, got %+v", built)
	}
}
