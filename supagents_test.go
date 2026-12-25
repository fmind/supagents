package supagents_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	supagents "github.com/fmind/supagents/v4"
	"github.com/fmind/supagents/v4/internal/render"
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
		if err := clean.Unlink(orphan); err != nil {
			t.Fatalf("clean.Unlink(%s): %v", orphan, err)
		}
	}
	if err := (supagents.CleanPlan{}).Unlink(filepath.Join(cwd, "unrecorded.md")); err == nil || !strings.Contains(err.Error(), "no confinement root recorded") {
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
			symlinkOrSkip(t, src, out)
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
	symlinkOrSkip(t, outside, filepath.Join(linkDir, "reviewer.md"))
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
	if err := makeFIFO(filepath.Join(srcFIFO, "pipe.md"), 0o600); err != nil {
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
			res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: tc.allow})
			if res.ErrorCount() == 0 || len(res.Written) != 0 {
				t.Fatalf("%s must fail with 0 writes, got %+v", tc.name, res)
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
	if res := supagents.Build(supagents.Options{Scope: badScope, CWD: cwd}); len(res.FatalErrors) == 0 {
		t.Fatal("Build must fail on invalid Scope")
	}
	if res := supagents.Check(supagents.Options{Scope: badScope, CWD: cwd}); len(res.FatalErrors) == 0 {
		t.Fatal("Check must fail on invalid Scope")
	}
	if res := supagents.List(supagents.Options{Scope: badScope, CWD: cwd}); len(res.FatalErrors) == 0 {
		t.Fatal("List must fail on invalid Scope")
	}
	if res := supagents.PlanClean(supagents.Options{Scope: badScope, CWD: cwd}); !res.HasBlockers() {
		t.Fatal("PlanClean must fail on invalid Scope")
	}
	if res := supagents.InitSource(supagents.InitOptions{Stem: "x", Scope: badScope, CWD: cwd}); res.Err == nil {
		t.Fatal("InitSource must fail on invalid Scope")
	}

	warnDir := t.TempDir()
	writeSrc(t, filepath.Join(warnDir, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n")
	built := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: warnDir, Strict: true})
	if built.WarningCount() == 0 || len(built.Written) != 0 {
		t.Fatalf("strict Build with warnings must write nothing, got %+v", built)
	}
	checked := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, CWD: warnDir})
	if checked.WarningCount() == 0 || !checked.OrphanScanSkipped {
		t.Fatalf("Check with warnings must skip orphan scan, got %+v", checked)
	}
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: warnDir})
	if !clean.HasBlockers() {
		t.Fatalf("PlanClean with warnings must report blockers, got %+v", clean)
	}

	initDir := t.TempDir()
	first := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: map[string]bool{"CLAUDE": true}})
	if first.Err != nil {
		t.Fatalf("first InitSource failed: %v", first.Err)
	}
	second := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: map[string]bool{"CLAUDE": true}})
	if second.Err == nil || !strings.Contains(second.Err.Error(), "already exists") {
		t.Fatalf("second InitSource without Force must fail, got %v", second.Err)
	}
	if err := os.WriteFile(first.Path, []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	forced := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: map[string]bool{"CLAUDE": true}, Force: true})
	if forced.Err != nil {
		t.Fatalf("InitSource with Force failed: %v", forced.Err)
	}
	data, err := os.ReadFile(first.Path)
	if err != nil || !strings.Contains(string(data), "name: agent") {
		t.Fatalf("Force overwrite failed: (%q, %v)", data, err)
	}
	forcedAgain := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: map[string]bool{"CLAUDE": true}, Force: true})
	if forcedAgain.Err != nil {
		t.Fatalf("InitSource with Force (unchanged) failed: %v", forcedAgain.Err)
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
	}, map[string]bool{"CLAUDE": true})
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(repo, ".agents", "supagents")
	srcPath := writeSrc(t, srcDir, "agent.md", "---\nname: agent\nCLAUDE: {}\n---\nFirst.\n")

	built := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: repo, Strict: true})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 1 {
		t.Fatalf("Build via symlinked external target dir failed: %+v", built)
	}
	checked := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: repo})
	if len(checked.FatalErrors) > 0 || len(checked.SkippedUnchanged) != 1 {
		t.Fatalf("Check via symlinked external target dir failed: %+v", checked)
	}
	diff, err := built.DiffOutput(built.Plans[0].OutputPath, built.Plans[0].Rendered+"Extra.\n")
	if err != nil || !strings.Contains(diff, "+Extra.") {
		t.Fatalf("DiffOutput via symlinked external target dir failed: (%q, %v)", diff, err)
	}
	if err := os.Remove(srcPath); err != nil {
		t.Fatal(err)
	}
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: repo})
	if clean.HasBlockers() || len(clean.Orphans) != 1 {
		t.Fatalf("PlanClean via symlinked external target dir failed: %+v", clean)
	}
	if err := clean.Unlink(clean.Orphans[0]); err != nil {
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
		opts := supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: true}
		if res := supagents.List(opts); len(res.Sources) == 0 || len(res.Sources[0].Errors) == 0 {
			t.Fatalf("List(%q) must fail closed: %+v", raw, res)
		}
		if res := supagents.Check(opts); res.ErrorCount() == 0 {
			t.Fatalf("Check(%q) must fail closed: %+v", raw, res)
		}
		if res := supagents.Build(opts); res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("Build(%q) must fail closed without writes: %+v", raw, res)
		}
		if res := supagents.PlanClean(opts); !res.HasBlockers() {
			t.Fatalf("PlanClean(%q) must block cleanup: %+v", raw, res)
		}
	}
}

func TestRelativeAndTildeOutputDotDotSymlinkRejected(t *testing.T) {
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
	res := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: true})
	if res.ErrorCount() == 0 || len(res.Written) != 0 {
		t.Fatalf("relative OUTPUT link/.. must fail closed, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(outside, "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("relative OUTPUT link/.. wrote outside scope")
	}

	// Global ~/ OUTPUT traversing a symlink with .. must also fail closed.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	gAgents := filepath.Join(home, ".claude", "agents")
	if err := os.MkdirAll(gAgents, 0o700); err != nil {
		t.Fatal(err)
	}
	gOutside := t.TempDir()
	if err := os.Symlink(gOutside, filepath.Join(gAgents, "link")); err != nil {
		t.Fatal(err)
	}
	writeSrc(t, filepath.Join(home, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE:\n  OUTPUT: ~/.claude/agents/link/../agent.md\n---\nBody.\n")
	gRes := supagents.Build(supagents.Options{Scope: supagents.ScopeGlobal, CWD: t.TempDir(), AllowCustomOutput: true})
	if gRes.ErrorCount() == 0 || len(gRes.Written) != 0 {
		t.Fatalf("tilde OUTPUT link/.. must fail closed, got %+v", gRes)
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
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if !clean.HasBlockers() || len(clean.Orphans) != 0 {
		t.Fatalf("PlanClean must block on render error, got %+v", clean)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("orphan should remain untouched: %v", err)
	}

	// Duplicate output collision must block orphan deletion.
	cwdDup := t.TempDir()
	orphanDup := writeSrc(t, filepath.Join(cwdDup, ".claude", "agents"), "old.md", "---\n"+marker+"\n---\nOld.\n")
	targetOut := filepath.Join(cwdDup, ".claude", "agents", "shared.md")
	writeSrc(t, filepath.Join(cwdDup, ".agents", "supagents"), "one.md", "---\nname: one\nCLAUDE:\n  OUTPUT: "+targetOut+"\n---\nOne.\n")
	writeSrc(t, filepath.Join(cwdDup, ".agents", "supagents"), "two.md", "---\nname: two\nCLAUDE:\n  OUTPUT: "+targetOut+"\n---\nTwo.\n")
	cleanDup := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdDup})
	if !cleanDup.HasBlockers() || len(cleanDup.Orphans) != 0 {
		t.Fatalf("PlanClean must block on duplicate OUTPUT collision, got %+v", cleanDup)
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
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(cwd, ".agents", "supagents")
	writeSrc(t, srcDir, "a.md", "---\nname: a\nAGY: {}\n---\nAlpha.\n")
	writeSrc(t, srcDir, "b.md", "---\nname: b\nCLAUDE: {}\n---\nBeta.\n")
	built := supagents.Build(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Strict: true})
	if len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 2 {
		t.Fatalf("initial build failed: %+v", built)
	}
	marker, err := render.MarkerLine("retired.md")
	if err != nil {
		t.Fatal(err)
	}
	orphan := writeSrc(t, filepath.Join(cwd, ".agents", "agents"), "retired.md", "---\n"+marker+"\n---\nOld.\n")

	checked := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: map[string]bool{"CLAUDE": true}})
	if len(checked.FatalErrors) > 0 || len(checked.Orphans) != 1 || checked.Orphans[0] != orphan {
		t.Fatalf("filtered Check must protect sibling AGY output and flag only retired.md: %+v", checked)
	}
	clean := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: map[string]bool{"CLAUDE": true}})
	if clean.HasBlockers() || len(clean.Orphans) != 1 || clean.Orphans[0] != orphan {
		t.Fatalf("filtered PlanClean must protect sibling AGY output and flag only retired.md: %+v", clean)
	}
}

func TestUnknownTargetsFailClosedAndInitAcceptsMDSuffix(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	bad := supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, Targets: map[string]bool{"CLAUD": true}}
	if res := supagents.Build(bad); len(res.FatalErrors) == 0 {
		t.Fatal("Build must fail on unknown target")
	}
	if res := supagents.Check(bad); len(res.FatalErrors) == 0 {
		t.Fatal("Check must fail on unknown target")
	}
	if res := supagents.List(bad); len(res.FatalErrors) == 0 {
		t.Fatal("List must fail on unknown target")
	}
	if res := supagents.PlanClean(bad); !res.HasBlockers() {
		t.Fatal("PlanClean must fail on unknown target")
	}
	initRes := supagents.InitSource(supagents.InitOptions{
		Stem:    "reviewer.md",
		Scope:   supagents.ScopeProject,
		CWD:     cwd,
		Targets: map[string]bool{"claude": true},
	})
	if initRes.Err != nil || filepath.Base(initRes.Path) != "reviewer.md" {
		t.Fatalf("InitSource(reviewer.md) = %+v, want success with reviewer.md", initRes)
	}
	if badMD := supagents.InitSource(supagents.InitOptions{Stem: "BAD.md", Scope: supagents.ScopeProject, CWD: cwd}); badMD.Err == nil || badMD.Path != "BAD.md" {
		t.Fatalf("InitSource(BAD.md) = %+v, want error with Path=BAD.md", badMD)
	}

	// Verify deprecated UnlinkOrphan remains functional in v4.
	marker, err := render.MarkerLine("old.md")
	if err != nil {
		t.Fatal(err)
	}
	owned := writeSrc(t, cwd, "owned.md", "---\n"+marker+"\n---\nOwned.\n")
	unowned := writeSrc(t, cwd, "unowned.md", "handwritten\n")
	if err := supagents.UnlinkOrphan(unowned); err == nil {
		t.Fatal("UnlinkOrphan must refuse unowned file")
	}
	if err := supagents.UnlinkOrphan(owned); err != nil {
		t.Fatalf("UnlinkOrphan(owned) failed: %v", err)
	}
}
