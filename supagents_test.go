package supagents_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pelletier/go-toml/v2"

	supagents "github.com/fmind/supagents/v7"
	"github.com/fmind/supagents/v7/internal/render"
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

	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !built.OK(true) {
		t.Fatalf("unexpected build issues: err=%v built=%+v", err, built)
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

	checked, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Check(t.Context())
	if err != nil || !checked.OK(true) || len(checked.Unchanged) != 3 {
		t.Fatalf("unexpected check summary: err=%v checked=%+v", err, checked)
	}

	if err := os.Remove(filepath.Join(srcDir, "reviewer.md")); err != nil {
		t.Fatal(err)
	}
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).PlanClean(t.Context())
	if err != nil || !clean.OK() || len(clean.Orphans) != 3 {
		t.Fatalf("unexpected clean plan: err=%v clean=%+v", err, clean)
	}
	if orphanDiff, diffErr := clean.Diff(clean.Orphans[0]); diffErr != nil || !strings.Contains(orphanDiff, "+++ /dev/null") {
		t.Fatalf("CleanPlan.Diff(orphan) = (%q, %v), want deletion diff", orphanDiff, diffErr)
	}
	if _, diffErr := (supagents.CleanPlan{}).Diff(filepath.Join(cwd, "unrecorded.md")); diffErr == nil || !strings.Contains(diffErr.Error(), "no confinement root recorded") {
		t.Fatalf("zero CleanPlan.Diff must fail closed, got %v", diffErr)
	}
	for _, orphan := range clean.Orphans {
		if err := clean.Unlink(t.Context(), orphan); err != nil {
			t.Fatalf("clean.Unlink(%s): %v", orphan, err)
		}
	}
	if err := (supagents.CleanPlan{}).Unlink(t.Context(), filepath.Join(cwd, "unrecorded.md")); err == nil || !strings.Contains(err.Error(), "no confinement root recorded") {
		t.Fatalf("zero CleanPlan.Unlink must fail closed, got %v", err)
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
		res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || res.OK(false) || len(res.Written) != 0 {
			t.Fatalf("fields %q should fail without writes: err=%v res=%+v", fields, err, res)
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
			symlinkOrSkip(t, src, out)
		}
		res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || res.ErrorCount() == 0 || len(res.FatalErrors) == 0 || len(res.Written) != 0 {
			t.Fatalf("kind %s should fail before writes: err=%v res=%+v", kind, err, res)
		}
		if kind == "handwritten" && !errors.Is(res.FatalErrors[0], supagents.ErrUnownedFile) {
			t.Fatalf("handwritten FatalErrors[0] = %v, want ErrUnownedFile", res.FatalErrors[0])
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
	if err := makeFIFO(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fifo, filepath.Join(srcDir, "agent.md")); err != nil {
		t.Fatal(err)
	}
	res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || len(res.FatalErrors) == 0 || !strings.Contains(res.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected FIFO rejection, err=%v got %+v", err, res.FatalErrors)
	}

	cwd2 := t.TempDir()
	writeSrc(t, filepath.Join(cwd2, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../.git/agent.md\n---\nBody.\n")
	res2, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd2, AllowCustomOutput: true}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || res2.ErrorCount() == 0 || len(res2.Written) != 0 {
		t.Fatalf("expected protected dir rejection, err=%v got %+v", err, res2)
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
		res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: allow}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("escaping OUTPUT (allow=%v) must fail without writes: err=%v res=%+v", allow, err, res)
		}
	}

	// In-scope custom OUTPUT requires AllowCustomOutput.
	cwdCustom := t.TempDir()
	writeSrc(t, filepath.Join(cwdCustom, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../custom/agent.md\n---\nBody.\n")
	denied, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: false}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || denied.ErrorCount() == 0 || len(denied.Written) != 0 {
		t.Fatalf("in-scope custom OUTPUT without AllowCustomOutput must fail: err=%v res=%+v", err, denied)
	}
	allowed, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: true}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || !allowed.OK(true) || len(allowed.Written) != 1 {
		t.Fatalf("in-scope custom OUTPUT with AllowCustomOutput must succeed: err=%v res=%+v", err, allowed)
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
	danglingRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: repo}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || danglingRes.ErrorCount() == 0 {
		t.Fatalf("dangling symlink output dir must fail closed: err=%v res=%+v", err, danglingRes)
	}
	if len(danglingRes.Written) != 0 {
		t.Fatalf("dangling symlink output dir must not write sibling targets: %+v", danglingRes.Written)
	}
}

func TestInitSourceDefaultsAndSymlinkRefusal(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	_, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: supagents.DefaultConfig(), CWD: cwd}).Init(t.Context(), "true", supagents.InitOptions{})
	if err != nil {
		t.Fatalf("InitSource(true): %v", err)
	}
	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !built.OK(true) || len(built.Written) != 13 {
		t.Fatalf("expected clean 13-target build, err=%v got %+v", err, built)
	}

	linkDir := t.TempDir()
	outside := filepath.Join(linkDir, "outside.md")
	_ = os.WriteFile(outside, []byte("keep"), 0o600)
	symlinkOrSkip(t, outside, filepath.Join(linkDir, "reviewer.md"))
	_, badErr := (supagents.Workspace{Scope: supagents.ScopeProject, Config: supagents.DefaultConfig(), CWD: cwd, SourceDir: linkDir}).Init(t.Context(), "reviewer", supagents.InitOptions{Force: true})
	if badErr == nil || !errors.Is(badErr, supagents.ErrSymlink) {
		t.Fatalf("expected ErrSymlink refusal, got %v", badErr)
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
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || !res.OK(true) || len(res.Written) != 1 {
		t.Fatalf("unexpected build: err=%v res=%+v", err, res)
	}
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir}).PlanClean(t.Context())
	if err != nil || !clean.OK() || len(clean.Orphans) != 0 {
		t.Fatalf("marked source must not be reported as orphan: err=%v clean=%+v", err, clean)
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
	if err := makeFIFO(filepath.Join(srcFIFO, "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	resFIFO, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwdFIFO}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || len(resFIFO.FatalErrors) == 0 || !strings.Contains(resFIFO.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected direct FIFO rejection, err=%v got %+v", err, resFIFO.FatalErrors)
	}

	cwdDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwdDir, ".agents", "supagents", "folder.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	resDir, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwdDir}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || len(resDir.FatalErrors) == 0 || !strings.Contains(resDir.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected .md directory rejection, err=%v got %+v", err, resDir.FatalErrors)
	}
}

func TestPublicAPITargetSlices(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	initRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: supagents.DefaultConfig(), CWD: cwd, Targets: []string{"claude"}}).Init(t.Context(), "reviewer", supagents.InitOptions{})
	if err != nil {
		t.Fatalf("InitSource failed: %v", err)
	}
	if len(initRes.Targets) != 1 || initRes.Targets[0] != "CLAUDE" {
		t.Fatalf("InitSource targets = %v, want [CLAUDE]", initRes.Targets)
	}

	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"claude"}}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || !built.OK(true) || len(built.Written) != 1 {
		t.Fatalf("expected 1 write for lowercase target filter, err=%v got %+v", err, built)
	}

	// Empty slice selects all targets unambiguously.
	listed, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{}}).List(t.Context())
	if err != nil || !listed.OK(true) || len(listed.Plans) != 1 {
		t.Fatalf("empty Targets slice should match all targets: err=%v listed=%+v", err, listed)
	}
}

func TestOutputDotDotSymlinkBypassAndTrailingSlashRejected(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	cases := []struct {
		name  string
		allow bool
		setup func(repo, outside string) (output, forbidden string)
	}{
		{
			name: "outside_link_dotdot", allow: false,
			setup: func(repo, outside string) (string, string) {
				sub := filepath.Join(repo, ".claude", "agents", "sub")
				_ = os.MkdirAll(sub, 0o700)
				link := filepath.Join(outside, "link")
				_ = os.Symlink(sub, link)
				return link + "/../agent.md", filepath.Join(outside, "agent.md")
			},
		},
		{
			name: "outside_link_dotdot_allowed", allow: true,
			setup: func(repo, outside string) (string, string) {
				sub := filepath.Join(repo, ".claude", "agents", "sub")
				_ = os.MkdirAll(sub, 0o700)
				link := filepath.Join(outside, "link")
				_ = os.Symlink(sub, link)
				return link + "/../agent.md", filepath.Join(outside, "agent.md")
			},
		},
		{
			name: "git_link_dotdot", allow: false,
			setup: func(repo, _ string) (string, string) {
				sub := filepath.Join(repo, ".claude", "agents", "sub")
				_ = os.MkdirAll(sub, 0o700)
				_ = os.MkdirAll(filepath.Join(repo, ".git"), 0o700)
				link := filepath.Join(repo, ".git", "link")
				_ = os.Symlink(sub, link)
				return link + "/../agent.md", filepath.Join(repo, ".git", "agent.md")
			},
		},
		{
			name: "git_link_dotdot_allowed", allow: true,
			setup: func(repo, _ string) (string, string) {
				sub := filepath.Join(repo, ".claude", "agents", "sub")
				_ = os.MkdirAll(sub, 0o700)
				_ = os.MkdirAll(filepath.Join(repo, ".git"), 0o700)
				link := filepath.Join(repo, ".git", "link")
				_ = os.Symlink(sub, link)
				return link + "/../agent.md", filepath.Join(repo, ".git", "agent.md")
			},
		},
		{
			name: "trailing_slash", allow: false,
			setup: func(repo, _ string) (string, string) {
				p := filepath.Join(repo, ".claude", "agents", "a.md")
				return p + "/", p
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			repo := filepath.Join(base, "repo")
			outside := filepath.Join(base, "outside")
			if err := os.MkdirAll(outside, 0o700); err != nil {
				t.Fatal(err)
			}
			output, forbidden := tc.setup(repo, outside)
			writeSrc(t, filepath.Join(repo, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: "+output+"\n---\nBody.\n")
			res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: tc.allow}).Build(t.Context(), supagents.BuildOptions{})
			if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
				t.Fatalf("%s must fail with 0 writes, err=%v got %+v", tc.name, err, res)
			}
			if _, err := os.Stat(forbidden); !os.IsNotExist(err) {
				t.Fatalf("%s wrote forbidden path %s", tc.name, forbidden)
			}
		})
	}
}

func TestInvalidScopeAndStrictWarningsBlockOperations(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	badScope := supagents.Scope("PROJECT")
	if _, err := (supagents.Workspace{Scope: badScope, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{}); err == nil {
		t.Fatal("Build must fail on invalid Scope")
	}
	if _, err := (supagents.Workspace{Scope: badScope, CWD: cwd}).Check(t.Context()); err == nil {
		t.Fatal("Check must fail on invalid Scope")
	}
	if _, err := (supagents.Workspace{Scope: badScope, CWD: cwd}).List(t.Context()); err == nil {
		t.Fatal("List must fail on invalid Scope")
	}
	if _, err := (supagents.Workspace{Scope: badScope, CWD: cwd}).PlanClean(t.Context()); err == nil {
		t.Fatal("PlanClean must fail on invalid Scope")
	}
	if _, err := (supagents.Workspace{Scope: badScope, CWD: cwd}).Init(t.Context(), "x", supagents.InitOptions{}); err == nil {
		t.Fatal("InitSource must fail on invalid Scope")
	}

	warnDir := t.TempDir()
	writeSrc(t, filepath.Join(warnDir, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n")
	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: warnDir}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || built.OK(true) || built.WarningCount() == 0 || len(built.Written) != 0 {
		t.Fatalf("strict Build with warnings must write nothing, err=%v got %+v", err, built)
	}
	checked, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: warnDir}).Check(t.Context())
	if err != nil || checked.WarningCount() == 0 || !checked.OrphanScanSkipped {
		t.Fatalf("Check with warnings must skip orphan scan, err=%v got %+v", err, checked)
	}
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: warnDir}).PlanClean(t.Context())
	if err != nil || clean.OK() {
		t.Fatalf("PlanClean with warnings must report blockers, err=%v got %+v", err, clean)
	}

	initDir := t.TempDir()
	first, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}}).Init(t.Context(), "agent", supagents.InitOptions{})
	if err != nil {
		t.Fatalf("first InitSource failed: %v", err)
	}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}}).Init(t.Context(), "agent", supagents.InitOptions{}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second InitSource without Force must fail, got %v", err)
	}
	if err := os.WriteFile(first.Path, []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}}).Init(t.Context(), "agent", supagents.InitOptions{Force: true}); err != nil {
		t.Fatalf("InitSource with Force failed: %v", err)
	}
	data, err := os.ReadFile(first.Path)
	if err != nil || !strings.Contains(string(data), "name: agent") {
		t.Fatalf("Force overwrite failed: (%q, %v)", data, err)
	}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}}).Init(t.Context(), "agent", supagents.InitOptions{Force: true}); err != nil {
		t.Fatalf("InitSource with Force (unchanged) failed: %v", err)
	}
}

func TestExternalSymlinkedTargetDirLifecycle(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	realExt := filepath.Join(base, "real-ext")
	if err := os.MkdirAll(realExt, 0o700); err != nil {
		t.Fatal(err)
	}
	linkExt := filepath.Join(base, "link-ext")
	if err := os.Symlink(realExt, linkExt); err != nil {
		t.Fatal(err)
	}
	extOut := filepath.Join(linkExt, "agents")
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"CLAUDE": {GlobalPath: "~/.claude/agents", ProjectPath: extOut, FilenameSuffix: ".md", Format: supagents.FormatMarkdown, BodyKey: "developer_instructions"},
	})
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(repo, ".agents", "supagents")
	srcPath := writeSrc(t, srcDir, "agent.md", "---\nname: agent\nCLAUDE: {}\n---\nFirst.\n")

	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !built.OK(true) || len(built.Written) != 1 {
		t.Fatalf("Build via symlinked external target dir failed: err=%v got %+v", err, built)
	}
	checked, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).Check(t.Context())
	if err != nil || !checked.OK(true) || len(checked.Unchanged) != 1 {
		t.Fatalf("Check via symlinked external target dir failed: err=%v got %+v", err, checked)
	}

	// Update source and verify BuildResult.Diff(path) works without passing content back.
	writeSrc(t, srcDir, "agent.md", "---\nname: agent\nCLAUDE: {}\n---\nFirst.\nExtra.\n")
	dry, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).Build(t.Context(), supagents.BuildOptions{DryRun: true})
	if err != nil || !dry.OK(true) || len(dry.Written) != 1 {
		t.Fatalf("dry Build failed: err=%v got %+v", err, dry)
	}
	diff, err := dry.Diff(dry.Plans[0].OutputPath)
	if err != nil || !strings.Contains(diff, "+Extra.") {
		t.Fatalf("Diff via symlinked external target dir failed: (%q, %v)", diff, err)
	}
	if err := os.Remove(srcPath); err != nil {
		t.Fatal(err)
	}
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).PlanClean(t.Context())
	if err != nil || !clean.OK() || len(clean.Orphans) != 1 {
		t.Fatalf("PlanClean via symlinked external target dir failed: err=%v got %+v", err, clean)
	}
	if err := clean.Unlink(t.Context(), clean.Orphans[0]); err != nil {
		t.Fatalf("CleanPlan.Unlink via symlinked external target dir failed: %v", err)
	}
}

func TestUNCOutputDirectivesFailClosedAcrossCommands(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"//attacker.example/share/agent.md",
		`\\attacker.example\share\agent.md`,
		`\\?\UNC\attacker.example\share\agent.md`,
	} {
		cwd := t.TempDir()
		writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE:\n  OUTPUT: "+raw+"\n---\nBody.\n")
		opts := supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: true}
		if res, err := opts.List(t.Context()); err != nil || res.OK(false) {
			t.Fatalf("List(%q) must fail closed: err=%v res=%+v", raw, err, res)
		}
		if res, err := opts.Check(t.Context()); err != nil || res.ErrorCount() == 0 {
			t.Fatalf("Check(%q) must fail closed: err=%v res=%+v", raw, err, res)
		}
		if res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: true}).Build(t.Context(), supagents.BuildOptions{}); err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("Build(%q) must fail closed without writes: err=%v res=%+v", raw, err, res)
		}
		if res, err := opts.PlanClean(t.Context()); err != nil || res.OK() {
			t.Fatalf("PlanClean(%q) must block cleanup: err=%v res=%+v", raw, err, res)
		}
	}
}

func TestRelativeAndTildeOutputDotDotSymlinkRejected(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	// Relative OUTPUT traversing a symlink with .. must not be cleaned away before inspection.
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	sub := filepath.Join(repo, ".claude", "agents", "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(repo, ".claude", "agents", "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	writeSrc(t, filepath.Join(repo, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE:\n  OUTPUT: ../../.claude/agents/link/../agent.md\n---\nBody.\n")
	res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: true}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
		t.Fatalf("relative OUTPUT link/.. must fail closed, err=%v got %+v", err, res)
	}
	if _, err := os.Stat(filepath.Join(outside, "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("relative OUTPUT link/.. wrote outside scope")
	}

	// Global ~/ OUTPUT traversing a symlink with .. must also fail closed using HomeDir without mutating process env.
	home := t.TempDir()
	gAgents := filepath.Join(home, ".claude", "agents")
	if err := os.MkdirAll(gAgents, 0o700); err != nil {
		t.Fatal(err)
	}
	gOutside := t.TempDir()
	if err := os.Symlink(gOutside, filepath.Join(gAgents, "link")); err != nil {
		t.Fatal(err)
	}
	writeSrc(t, filepath.Join(home, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE:\n  OUTPUT: ~/.claude/agents/link/../agent.md\n---\nBody.\n")
	gRes, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, CWD: t.TempDir(), HomeDir: home, AllowCustomOutput: true}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || gRes.ErrorCount() == 0 || len(gRes.Written) != 0 {
		t.Fatalf("tilde OUTPUT link/.. must fail closed, err=%v got %+v", err, gRes)
	}
	if _, err := os.Stat(filepath.Join(gOutside, "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("tilde OUTPUT link/.. wrote outside scope")
	}
}

func TestPlanCleanBlocksOnRenderErrorsAndCollisions(t *testing.T) {
	t.Parallel()
	// Render-time error (Codex missing description) must block orphan deletion.
	cwd := t.TempDir()
	marker, err := render.MarkerLine("old.md")
	if err != nil {
		t.Fatal(err)
	}
	orphan := writeSrc(t, filepath.Join(cwd, ".claude", "agents"), "old.md", "---\n"+marker+"\n---\nOld.\n")
	writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "reviewer.md", "---\nname: reviewer\nCODEX: {}\n---\nBody.\n")
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).PlanClean(t.Context())
	if err != nil || clean.OK() || len(clean.Orphans) != 0 {
		t.Fatalf("PlanClean must block on render error, err=%v got %+v", err, clean)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("orphan should remain untouched: %v", err)
	}

	// Duplicate output collision must block orphan deletion and wrap ErrCollision.
	cwdDup := t.TempDir()
	orphanDup := writeSrc(t, filepath.Join(cwdDup, ".claude", "agents"), "old.md", "---\n"+marker+"\n---\nOld.\n")
	targetOut := filepath.Join(cwdDup, ".claude", "agents", "shared.md")
	writeSrc(t, filepath.Join(cwdDup, ".agents", "supagents"), "one.md", "---\nname: one\nCLAUDE:\n  OUTPUT: "+targetOut+"\n---\nOne.\n")
	writeSrc(t, filepath.Join(cwdDup, ".agents", "supagents"), "two.md", "---\nname: two\nCLAUDE:\n  OUTPUT: "+targetOut+"\n---\nTwo.\n")
	cleanDup, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwdDup}).PlanClean(t.Context())
	if err != nil || cleanDup.OK() || len(cleanDup.Orphans) != 0 {
		t.Fatalf("PlanClean must block on duplicate OUTPUT collision, err=%v got %+v", err, cleanDup)
	}
	if !errors.Is(cleanDup.FatalErrors[0], supagents.ErrCollision) {
		t.Fatalf("collision error = %v, want ErrCollision", cleanDup.FatalErrors[0])
	}
	if _, err := os.Stat(orphanDup); err != nil {
		t.Fatalf("orphanDup should remain untouched: %v", err)
	}
}

func TestTargetFilteredCleanProtectsSiblingOutputs(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"AGY":    {GlobalPath: "~/.gemini/config/agents", ProjectPath: ".agents/agents", FilenameSuffix: ".md", Format: supagents.FormatMarkdown, BodyKey: "developer_instructions"},
		"CLAUDE": {GlobalPath: "~/.claude/agents", ProjectPath: ".agents/agents", FilenameSuffix: ".md", Format: supagents.FormatMarkdown, BodyKey: "developer_instructions"},
	})
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	writeSrc(t, srcDir, "a.md", "---\nname: a\nAGY: {}\n---\nAlpha.\n")
	writeSrc(t, srcDir, "b.md", "---\nname: b\nCLAUDE: {}\n---\nBeta.\n")
	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !built.OK(true) || len(built.Written) != 2 {
		t.Fatalf("initial build failed: err=%v got %+v", err, built)
	}
	marker, err := render.MarkerLine("retired.md")
	if err != nil {
		t.Fatal(err)
	}
	orphan := writeSrc(t, filepath.Join(cwd, ".agents", "agents"), "retired.md", "---\n"+marker+"\n---\nOld.\n")

	checked, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: []string{"CLAUDE"}}).Check(t.Context())
	if err != nil || len(checked.FatalErrors) > 0 || len(checked.Obsolete) != 1 || checked.Obsolete[0] != orphan {
		t.Fatalf("filtered Check must protect sibling AGY output and flag only retired.md: err=%v got %+v", err, checked)
	}
	delDiff, err := checked.Diff(orphan)
	if err != nil || !strings.Contains(delDiff, "+++ /dev/null") {
		t.Fatalf("CheckResult.Diff(orphan) = (%q, %v)", delDiff, err)
	}
	clean, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: []string{"CLAUDE"}}).PlanClean(t.Context())
	if err != nil || !clean.OK() || len(clean.Orphans) != 1 || clean.Orphans[0] != orphan {
		t.Fatalf("filtered PlanClean must protect sibling AGY output and flag only retired.md: err=%v got %+v", err, clean)
	}
}

func TestUnknownTargetsFailClosedAndInitAcceptsMDSuffix(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	bad := supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"CLAUD"}}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"CLAUD"}}).Build(t.Context(), supagents.BuildOptions{}); err == nil {
		t.Fatal("Build must fail on unknown target")
	}
	if _, err := bad.Check(t.Context()); err == nil {
		t.Fatal("Check must fail on unknown target")
	}
	if _, err := bad.List(t.Context()); err == nil {
		t.Fatal("List must fail on unknown target")
	}
	if _, err := bad.PlanClean(t.Context()); err == nil {
		t.Fatal("PlanClean must fail on unknown target")
	}
	initRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"claude"}}).Init(t.Context(), "reviewer.md", supagents.InitOptions{})
	if err != nil || filepath.Base(initRes.Path) != "reviewer.md" {
		t.Fatalf("InitSource(reviewer.md) = (%+v, %v), want success with reviewer.md", initRes, err)
	}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Init(t.Context(), "BAD.md", supagents.InitOptions{}); err == nil {
		t.Fatal("InitSource(BAD.md) must fail")
	}
}

func TestInitForceNonUTF8AndMissingExplicitSourceDir(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	explicitSrc := filepath.Join(cwd, "nested", "custom-sources")

	// Explicit non-existent SourceDir is created and written cleanly.
	res, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, SourceDir: explicitSrc, Targets: []string{"CLAUDE"}}).Init(t.Context(), "reviewer", supagents.InitOptions{})
	if err != nil || res.Path != filepath.Join(explicitSrc, "reviewer.md") {
		t.Fatalf("InitSource(new explicit SourceDir) = (%+v, %v)", res, err)
	}

	// Corrupt/non-UTF-8 regular file passes --force --dry-run and succeeds on real --force.
	if err := os.WriteFile(res.Path, []byte{0xff, 0xfe, 0x00}, 0o600); err != nil {
		t.Fatal(err)
	}
	dryRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, SourceDir: explicitSrc, Targets: []string{"CLAUDE"}}).Init(t.Context(), "reviewer", supagents.InitOptions{Force: true, DryRun: true})
	if err != nil || dryRes.Path != res.Path {
		t.Fatalf("InitSource(--force --dry-run on non-UTF-8) = (%+v, %v)", dryRes, err)
	}
	realRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, SourceDir: explicitSrc, Targets: []string{"CLAUDE"}}).Init(t.Context(), "reviewer", supagents.InitOptions{Force: true})
	if err != nil || realRes.Path != res.Path {
		t.Fatalf("InitSource(--force on non-UTF-8) = (%+v, %v)", realRes, err)
	}
	got, err := os.ReadFile(res.Path)
	if err != nil || !strings.Contains(string(got), "name: reviewer") {
		t.Fatalf("InitSource(--force) did not overwrite non-UTF-8 file: (%q, %v)", got, err)
	}
}

func TestOutputParentRegularFileFailsPreflight(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "agent.md", "---\nname: agent\nAGY: {}\nCLAUDE: {}\n---\nBody.\n")
	if err := os.WriteFile(filepath.Join(cwd, ".claude"), []byte("not a dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dryRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{DryRun: true})
	if err != nil || dryRes.ErrorCount() == 0 {
		t.Fatalf("Build --dry-run must fail when .claude is a regular file: err=%v res=%+v", err, dryRes)
	}
	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || built.ErrorCount() == 0 || len(built.Written) != 0 {
		t.Fatalf("Build must fail preflight without writing sibling AGY: err=%v res=%+v", err, built)
	}
	if _, err := os.Stat(filepath.Join(cwd, ".agents", "agents", "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("sibling AGY output was written despite broken .claude parent")
	}
}

func TestRelativeSourceDirResolvesAgainstCWDAndRequiresScope(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	writeSrc(t, filepath.Join(cwd, "dot_agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE: {}\n---\nBody.\n")

	// Omitting Scope with explicit SourceDir fails closed with ErrScopeRequired.
	if _, err := (supagents.Workspace{CWD: cwd, SourceDir: "dot_agents/supagents"}).Build(t.Context(), supagents.BuildOptions{}); !errors.Is(err, supagents.ErrScopeRequired) {
		t.Fatalf("Build without Scope err = %v, want ErrScopeRequired", err)
	}
	if _, err := (supagents.Workspace{CWD: cwd, SourceDir: "dot_agents/supagents"}).Init(t.Context(), "draft", supagents.InitOptions{}); !errors.Is(err, supagents.ErrScopeRequired) {
		t.Fatalf("InitSource without Scope err = %v, want ErrScopeRequired", err)
	}

	// Relative SourceDir resolves against opts.CWD, not process CWD.
	built, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, SourceDir: "dot_agents/supagents"}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !built.OK(true) || len(built.Written) != 1 {
		t.Fatalf("Build(relative SourceDir) = (err=%v, res=%+v)", err, built)
	}
	initRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd, SourceDir: "dot_agents/supagents", Targets: []string{"CLAUDE"}}).Init(t.Context(), "draft", supagents.InitOptions{})
	if err != nil || initRes.Path != filepath.Join(cwd, "dot_agents", "supagents", "draft.md") {
		t.Fatalf("InitSource(relative SourceDir) = (%+v, %v)", initRes, err)
	}
}

func TestProjectOnlyCustomTargetAndRequiredFields(t *testing.T) {
	t.Parallel()
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"LOCALONLY": {
			ProjectPath:    ".localonly/agents",
			RequiredFields: []string{"name", "team"},
		},
	})
	if err != nil {
		t.Fatalf("NewConfig(project-only) failed: %v", err)
	}

	cwd := t.TempDir()
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	writeSrc(t, srcDir, "agent.md", "---\nname: agent\nLOCALONLY: {}\n---\nBody.\n")

	missingField, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || missingField.OK(false) || !strings.Contains(missingField.Sources[0].Errors[0], "team") {
		t.Fatalf("expected missing required_fields error, err=%v res=%+v", err, missingField)
	}

	writeSrc(t, srcDir, "agent.md", "---\nname: agent\nteam: security\nLOCALONLY: {}\n---\nBody.\n")
	okBuild, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !okBuild.OK(true) || len(okBuild.Written) != 1 {
		t.Fatalf("project-only build failed: err=%v res=%+v", err, okBuild)
	}
	okCheck, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd}).Check(t.Context())
	if err != nil || !okCheck.OK(true) {
		t.Fatalf("project-only check failed: err=%v res=%+v", err, okCheck)
	}

	// Using a project-only target in global scope fails closed.
	home := t.TempDir()
	writeSrc(t, filepath.Join(home, ".agents", "supagents"), "agent.md", "---\nname: agent\nteam: security\nLOCALONLY: {}\n---\nBody.\n")
	globalRes, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, Config: cfg, CWD: cwd, HomeDir: home}).Build(t.Context(), supagents.BuildOptions{})
	if err != nil || globalRes.OK(false) || !strings.Contains(globalRes.Sources[0].Errors[0], "no global_path configured") {
		t.Fatalf("project-only target in global scope must fail closed: err=%v res=%+v", err, globalRes)
	}

	// Unfiltered InitSource under global scope skips project-only custom targets.
	mixedCfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"CLAUDE":    {GlobalPath: "~/.claude/agents", ProjectPath: ".claude/agents"},
		"LOCALONLY": {ProjectPath: ".localonly/agents"},
	})
	if err != nil {
		t.Fatal(err)
	}
	initHome := t.TempDir()
	initGlobal, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, Config: mixedCfg, CWD: cwd, HomeDir: initHome}).Init(t.Context(), "reviewer", supagents.InitOptions{})
	if err != nil || len(initGlobal.Targets) != 1 || initGlobal.Targets[0] != "CLAUDE" {
		t.Fatalf("InitSource(global with project-only target) = (%+v, %v), want [CLAUDE]", initGlobal, err)
	}

	// Nil Config honors HomeDir/.config/supagents/config.yaml instead of host XDG_CONFIG_HOME.
	isoHome := t.TempDir()
	writeSrc(t, filepath.Join(isoHome, ".config", "supagents"), "config.yaml", "targets:\n  CUSTOMHOME:\n    global_path: ~/.customhome/agents\n")
	writeSrc(t, filepath.Join(isoHome, ".agents", "supagents"), "agent.md", "---\nname: agent\nCUSTOMHOME: {}\n---\nBody.\n")
	isoBuilt, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, CWD: cwd, HomeDir: isoHome}).Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !isoBuilt.OK(true) || len(isoBuilt.Written) != 1 || isoBuilt.Written[0] != filepath.Join(isoHome, ".customhome", "agents", "agent.md") {
		t.Fatalf("Build with HomeDir and nil Config = (err=%v, res=%+v)", err, isoBuilt)
	}

	// Canceled context stops operations immediately.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd}).Build(canceled, supagents.BuildOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Build err = %v, want context.Canceled", err)
	}
}

func TestCompileInMemoryAndCleanPlanClean(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"_base.md": &fstest.MapFile{
			Data: []byte("---\nCLAUDE:\n  model: inherit\nCODEX:\n  sandbox_mode: read-only\n---\n{{BODY}}\n\n## Rules\nBe concise.\n"),
		},
		"reviewer.md": &fstest.MapFile{
			Data: []byte("---\nextends: _base\nname: reviewer\ndescription: Review diffs.\n---\nInspect assigned files.\n"),
		},
	}

	report, err := supagents.Compile(fsys, nil)
	if err != nil || !report.OK(true) || len(report.Plans) != 2 {
		t.Fatalf("Compile(all) = (err=%v, plans=%d, report=%+v)", err, len(report.Plans), report)
	}
	filtered, err := supagents.Compile(fsys, nil, "codex")
	if err != nil || !filtered.OK(true) || len(filtered.Plans) != 1 || filtered.Plans[0].TargetName != "CODEX" || filtered.Plans[0].OutputPath != "reviewer.toml" {
		t.Fatalf("Compile(codex) = (err=%v, plans=%+v)", err, filtered.Plans)
	}
	if !strings.Contains(filtered.Plans[0].Rendered, "Inspect assigned files.") || !strings.Contains(filtered.Plans[0].Rendered, "## Rules") {
		t.Fatalf("Compile(codex) rendered missing merged body:\n%s", filtered.Plans[0].Rendered)
	}
	if _, err := supagents.Compile(fsys, nil, "NO_SUCH"); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Fatalf("Compile(unknown) err = %v, want ErrUnknownTarget", err)
	}
	if _, err := supagents.Compile(nil, nil); err == nil {
		t.Fatal("Compile(nil) should fail")
	}

	// CleanPlan.Clean removes all orphans in one call.
	cwd := t.TempDir()
	ws := supagents.Workspace{Scope: supagents.ScopeProject, CWD: cwd}
	src := writeSrc(t, filepath.Join(cwd, ".agents", "supagents"), "reviewer.md", "---\nname: reviewer\ndescription: Review\nCLAUDE: {}\nCODEX: {}\n---\nReview.\n")
	if built, err := ws.Build(t.Context(), supagents.BuildOptions{Strict: true}); err != nil || !built.OK(true) {
		t.Fatalf("Build = (err=%v, res=%+v)", err, built)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	plan, err := ws.PlanClean(t.Context())
	if err != nil || !plan.OK() || len(plan.Orphans) != 2 {
		t.Fatalf("PlanClean = (err=%v, orphans=%v)", err, plan.Orphans)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (supagents.CleanPlan{}).Clean(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("CleanPlan.Clean(canceled) err = %v, want context.Canceled", err)
	}
	// TOCTOU unowned replacement returns *PathError carrying the failing path and ErrUnownedFile.
	if err := os.WriteFile(plan.Orphans[1], []byte("handwritten\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	partialRemoved, cleanErr := plan.Clean(t.Context())
	if len(partialRemoved) != 1 {
		t.Fatalf("CleanPlan.Clean partialRemoved = %v, want 1", partialRemoved)
	}
	pe, ok := errors.AsType[*supagents.PathError](cleanErr)
	if !ok || pe.Path != plan.Orphans[1] || !errors.Is(cleanErr, supagents.ErrUnownedFile) {
		t.Fatalf("CleanPlan.Clean TOCTOU err = %#v, want *PathError for %s wrapping ErrUnownedFile", cleanErr, plan.Orphans[1])
	}
}

func TestRelativeGlobalPathScopedToHomeAndListDetectsCollisions(t *testing.T) {
	t.Parallel()

	// Relative GlobalPath must resolve under Workspace.HomeDir, never process CWD.
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"REL": {GlobalPath: ".reltool/agents", ProjectPath: ".reltool/agents"},
	})
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cwd := t.TempDir()
	writeSrc(t, filepath.Join(home, ".agents", "supagents"), "agent.md", "---\nname: agent\nREL: {}\n---\nBody.\n")
	ws := supagents.Workspace{Scope: supagents.ScopeGlobal, Config: cfg, CWD: cwd, HomeDir: home}
	built, err := ws.Build(t.Context(), supagents.BuildOptions{Strict: true})
	wantOut := filepath.Join(home, ".reltool", "agents", "agent.md")
	if err != nil || !built.OK(true) || len(built.Written) != 1 || built.Written[0] != wantOut {
		t.Fatalf("Build(relative GlobalPath) = (err=%v, written=%v, res=%+v), want %s", err, built.Written, built, wantOut)
	}

	// Workspace.List must report output collisions just like Build/Check/PlanClean.
	colDir := t.TempDir()
	sharedOut := filepath.Join(colDir, ".claude", "agents", "shared.md")
	writeSrc(t, filepath.Join(colDir, ".agents", "supagents"), "one.md", "---\nname: one\nCLAUDE:\n  OUTPUT: "+sharedOut+"\n---\nOne.\n")
	writeSrc(t, filepath.Join(colDir, ".agents", "supagents"), "two.md", "---\nname: two\nCLAUDE:\n  OUTPUT: "+sharedOut+"\n---\nTwo.\n")
	listed, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: colDir}).List(t.Context())
	if err != nil || listed.OK(false) || len(listed.FatalErrors) == 0 || !errors.Is(listed.FatalErrors[0], supagents.ErrCollision) {
		t.Fatalf("List(collision) = (err=%v, res=%+v), want ErrCollision", err, listed)
	}

	// Strict dry-run build still classifies Written/Unchanged for diff preview while keeping OK(true) == false.
	warnDir := t.TempDir()
	writeSrc(t, filepath.Join(warnDir, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n")
	dryStrict, err := (supagents.Workspace{Scope: supagents.ScopeProject, CWD: warnDir}).Build(t.Context(), supagents.BuildOptions{DryRun: true, Strict: true})
	if err != nil || dryStrict.OK(true) || len(dryStrict.Written) != 1 {
		t.Fatalf("Build(DryRun+Strict+warning) = (err=%v, ok=%v, written=%v), want ok=false with 1 pending change", err, dryStrict.OK(true), dryStrict.Written)
	}
	if _, statErr := os.Stat(filepath.Join(warnDir, ".claude")); !os.IsNotExist(statErr) {
		t.Fatalf("Build(DryRun+Strict) must not write files")
	}

	// Explicit --target for single-scope custom target must fail closed in unsupported scope.
	projOnlyCfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
		"LOCALONLY": {ProjectPath: ".localonly/agents"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, Config: projOnlyCfg, CWD: cwd, HomeDir: home, Targets: []string{"LOCALONLY"}}).Init(t.Context(), "reviewer", supagents.InitOptions{}); err == nil || !strings.Contains(err.Error(), "no global_path configured") {
		t.Fatalf("Init(explicit project-only target in global scope) err = %v, want no global_path configured", err)
	}
}
