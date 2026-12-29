package supagents_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	supagents "github.com/fmind/supagents/v5"
	"github.com/fmind/supagents/v5/internal/render"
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

	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, Strict: true})
	if err != nil || len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || built.WarningCount() > 0 {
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

	checked, err := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if err != nil || len(checked.Changed) != 0 || len(checked.Unchanged) != 3 || len(checked.Obsolete) != 0 {
		t.Fatalf("unexpected check summary: err=%v checked=%+v", err, checked)
	}

	if err := os.Remove(filepath.Join(srcDir, "reviewer.md")); err != nil {
		t.Fatal(err)
	}
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if err != nil || clean.HasBlockers() || len(clean.Orphans) != 3 {
		t.Fatalf("unexpected clean plan: err=%v clean=%+v", err, clean)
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
		res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd})
		if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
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
		res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd})
		if err != nil || len(res.FatalErrors) == 0 || len(res.Written) != 0 {
			t.Fatalf("kind %s should fail before writes: err=%v res=%+v", kind, err, res)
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
	res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd})
	if err != nil || len(res.FatalErrors) == 0 || !strings.Contains(res.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected FIFO rejection, err=%v got %+v", err, res.FatalErrors)
	}

	cwd2 := t.TempDir()
	writeSrc(t, filepath.Join(cwd2, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../.git/agent.md\n---\nBody.\n")
	res2, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd2, AllowCustomOutput: true})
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
		res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: allow})
		if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("escaping OUTPUT (allow=%v) must fail without writes: err=%v res=%+v", allow, err, res)
		}
	}

	// In-scope custom OUTPUT requires AllowCustomOutput.
	cwdCustom := t.TempDir()
	writeSrc(t, filepath.Join(cwdCustom, ".agents", "supagents"), "agent.md", "---\nCLAUDE:\n  OUTPUT: ../../custom/agent.md\n---\nBody.\n")
	denied, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: false})
	if err != nil || denied.ErrorCount() == 0 || len(denied.Written) != 0 {
		t.Fatalf("in-scope custom OUTPUT without AllowCustomOutput must fail: err=%v res=%+v", err, denied)
	}
	allowed, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwdCustom, AllowCustomOutput: true})
	if err != nil || len(allowed.FatalErrors) > 0 || allowed.ErrorCount() > 0 || len(allowed.Written) != 1 {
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
	danglingRes, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: repo})
	if err != nil || (danglingRes.ErrorCount() == 0 && len(danglingRes.FatalErrors) == 0) {
		t.Fatalf("dangling symlink output dir must fail closed: err=%v res=%+v", err, danglingRes)
	}
	if len(danglingRes.Written) != 0 {
		t.Fatalf("dangling symlink output dir must not write sibling targets: %+v", danglingRes.Written)
	}
}

func TestInitSourceDefaultsAndSymlinkRefusal(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	_, err := supagents.InitSource(supagents.InitOptions{
		Stem:   "true",
		Scope:  supagents.ScopeProject,
		Config: supagents.DefaultConfig(),
		CWD:    cwd,
	})
	if err != nil {
		t.Fatalf("InitSource(true): %v", err)
	}
	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, Strict: true})
	if err != nil || len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || built.WarningCount() > 0 || len(built.Written) != 13 {
		t.Fatalf("expected clean 13-target build, err=%v got %+v", err, built)
	}

	linkDir := t.TempDir()
	outside := filepath.Join(linkDir, "outside.md")
	_ = os.WriteFile(outside, []byte("keep"), 0o600)
	symlinkOrSkip(t, outside, filepath.Join(linkDir, "reviewer.md"))
	_, badErr := supagents.InitSource(supagents.InitOptions{
		Stem:      "reviewer",
		Scope:     supagents.ScopeProject,
		Config:    supagents.DefaultConfig(),
		CWD:       cwd,
		SourceDir: linkDir,
		Force:     true,
	})
	if badErr == nil || !strings.Contains(badErr.Error(), "symlink") {
		t.Fatalf("expected symlink refusal, got %v", badErr)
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
	res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir})
	if err != nil || len(res.FatalErrors) > 0 || len(res.Written) != 1 {
		t.Fatalf("unexpected build: err=%v res=%+v", err, res)
	}
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, SourceDir: srcDir})
	if err != nil || clean.HasBlockers() || len(clean.Orphans) != 0 {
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
	resFIFO, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwdFIFO})
	if err != nil || len(resFIFO.FatalErrors) == 0 || !strings.Contains(resFIFO.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected direct FIFO rejection, err=%v got %+v", err, resFIFO.FatalErrors)
	}

	cwdDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwdDir, ".agents", "supagents", "folder.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	resDir, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwdDir})
	if err != nil || len(resDir.FatalErrors) == 0 || !strings.Contains(resDir.FatalErrors[0].Message, "not a regular file") {
		t.Fatalf("expected .md directory rejection, err=%v got %+v", err, resDir.FatalErrors)
	}
}

func TestPublicAPITargetSlices(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	initRes, err := supagents.InitSource(supagents.InitOptions{
		Stem:    "reviewer",
		Scope:   supagents.ScopeProject,
		Config:  supagents.DefaultConfig(),
		CWD:     cwd,
		Targets: []string{"claude"},
	})
	if err != nil {
		t.Fatalf("InitSource failed: %v", err)
	}
	if len(initRes.Targets) != 1 || initRes.Targets[0] != "CLAUDE" {
		t.Fatalf("InitSource targets = %v, want [CLAUDE]", initRes.Targets)
	}

	built, err := supagents.Build(supagents.BuildOptions{
		Scope:   supagents.ScopeProject,
		CWD:     cwd,
		Targets: []string{"claude"},
	})
	if err != nil || len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 1 {
		t.Fatalf("expected 1 write for lowercase target filter, err=%v got %+v", err, built)
	}

	// Empty slice selects all targets unambiguously.
	listed, err := supagents.List(supagents.Options{
		Scope:   supagents.ScopeProject,
		CWD:     cwd,
		Targets: []string{},
	})
	if err != nil || len(listed.Plans) != 1 {
		t.Fatalf("empty Targets slice should match all targets: err=%v plans=%+v", err, listed.Plans)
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
			res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: tc.allow})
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
	if _, err := supagents.Build(supagents.BuildOptions{Scope: badScope, CWD: cwd}); err == nil {
		t.Fatal("Build must fail on invalid Scope")
	}
	if _, err := supagents.Check(supagents.Options{Scope: badScope, CWD: cwd}); err == nil {
		t.Fatal("Check must fail on invalid Scope")
	}
	if _, err := supagents.List(supagents.Options{Scope: badScope, CWD: cwd}); err == nil {
		t.Fatal("List must fail on invalid Scope")
	}
	if _, err := supagents.PlanClean(supagents.Options{Scope: badScope, CWD: cwd}); err == nil {
		t.Fatal("PlanClean must fail on invalid Scope")
	}
	if _, err := supagents.InitSource(supagents.InitOptions{Stem: "x", Scope: badScope, CWD: cwd}); err == nil {
		t.Fatal("InitSource must fail on invalid Scope")
	}

	warnDir := t.TempDir()
	writeSrc(t, filepath.Join(warnDir, ".agents", "supagents"), "agent.md", "---\nname: agent\nCLAUDE: {}\nCLAUD: {}\n---\nBody.\n")
	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: warnDir, Strict: true})
	if err != nil || built.WarningCount() == 0 || len(built.Written) != 0 {
		t.Fatalf("strict Build with warnings must write nothing, err=%v got %+v", err, built)
	}
	checked, err := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, CWD: warnDir})
	if err != nil || checked.WarningCount() == 0 || !checked.OrphanScanSkipped {
		t.Fatalf("Check with warnings must skip orphan scan, err=%v got %+v", err, checked)
	}
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: warnDir})
	if err != nil || !clean.HasBlockers() {
		t.Fatalf("PlanClean with warnings must report blockers, err=%v got %+v", err, clean)
	}

	initDir := t.TempDir()
	first, err := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}})
	if err != nil {
		t.Fatalf("first InitSource failed: %v", err)
	}
	if _, err := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second InitSource without Force must fail, got %v", err)
	}
	if err := os.WriteFile(first.Path, []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}, Force: true}); err != nil {
		t.Fatalf("InitSource with Force failed: %v", err)
	}
	data, err := os.ReadFile(first.Path)
	if err != nil || !strings.Contains(string(data), "name: agent") {
		t.Fatalf("Force overwrite failed: (%q, %v)", data, err)
	}
	if _, err := supagents.InitSource(supagents.InitOptions{Stem: "agent", Scope: supagents.ScopeProject, CWD: initDir, Targets: []string{"CLAUDE"}, Force: true}); err != nil {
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

	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, Config: cfg, CWD: repo, Strict: true})
	if err != nil || len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 1 {
		t.Fatalf("Build via symlinked external target dir failed: err=%v got %+v", err, built)
	}
	checked, err := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: repo})
	if err != nil || len(checked.FatalErrors) > 0 || len(checked.Unchanged) != 1 {
		t.Fatalf("Check via symlinked external target dir failed: err=%v got %+v", err, checked)
	}
	diff, err := built.DiffOutput(built.Plans[0].OutputPath, built.Plans[0].Rendered+"Extra.\n")
	if err != nil || !strings.Contains(diff, "+Extra.") {
		t.Fatalf("DiffOutput via symlinked external target dir failed: (%q, %v)", diff, err)
	}
	if err := os.Remove(srcPath); err != nil {
		t.Fatal(err)
	}
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: repo})
	if err != nil || clean.HasBlockers() || len(clean.Orphans) != 1 {
		t.Fatalf("PlanClean via symlinked external target dir failed: err=%v got %+v", err, clean)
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
		if res, err := supagents.List(opts); err != nil || len(res.Sources) == 0 || len(res.Sources[0].Errors) == 0 {
			t.Fatalf("List(%q) must fail closed: err=%v res=%+v", raw, err, res)
		}
		if res, err := supagents.Check(opts); err != nil || res.ErrorCount() == 0 {
			t.Fatalf("Check(%q) must fail closed: err=%v res=%+v", raw, err, res)
		}
		if res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, AllowCustomOutput: true}); err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
			t.Fatalf("Build(%q) must fail closed without writes: err=%v res=%+v", raw, err, res)
		}
		if res, err := supagents.PlanClean(opts); err != nil || !res.HasBlockers() {
			t.Fatalf("PlanClean(%q) must block cleanup: err=%v res=%+v", raw, err, res)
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
	res, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: repo, AllowCustomOutput: true})
	if err != nil || res.ErrorCount() == 0 || len(res.Written) != 0 {
		t.Fatalf("relative OUTPUT link/.. must fail closed, err=%v got %+v", err, res)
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
	gRes, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeGlobal, CWD: t.TempDir(), AllowCustomOutput: true})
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
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwd})
	if err != nil || !clean.HasBlockers() || len(clean.Orphans) != 0 {
		t.Fatalf("PlanClean must block on render error, err=%v got %+v", err, clean)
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
	cleanDup, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, CWD: cwdDup})
	if err != nil || !cleanDup.HasBlockers() || len(cleanDup.Orphans) != 0 {
		t.Fatalf("PlanClean must block on duplicate OUTPUT collision, err=%v got %+v", err, cleanDup)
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
	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Strict: true})
	if err != nil || len(built.FatalErrors) > 0 || built.ErrorCount() > 0 || len(built.Written) != 2 {
		t.Fatalf("initial build failed: err=%v got %+v", err, built)
	}
	marker, err := render.MarkerLine("retired.md")
	if err != nil {
		t.Fatal(err)
	}
	orphan := writeSrc(t, filepath.Join(cwd, ".agents", "agents"), "retired.md", "---\n"+marker+"\n---\nOld.\n")

	checked, err := supagents.Check(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: []string{"CLAUDE"}})
	if err != nil || len(checked.FatalErrors) > 0 || len(checked.Obsolete) != 1 || checked.Obsolete[0] != orphan {
		t.Fatalf("filtered Check must protect sibling AGY output and flag only retired.md: err=%v got %+v", err, checked)
	}
	clean, err := supagents.PlanClean(supagents.Options{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: []string{"CLAUDE"}})
	if err != nil || clean.HasBlockers() || len(clean.Orphans) != 1 || clean.Orphans[0] != orphan {
		t.Fatalf("filtered PlanClean must protect sibling AGY output and flag only retired.md: err=%v got %+v", err, clean)
	}
}

func TestUnknownTargetsFailClosedAndInitAcceptsMDSuffix(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	bad := supagents.Options{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"CLAUD"}}
	if _, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, Targets: []string{"CLAUD"}}); err == nil {
		t.Fatal("Build must fail on unknown target")
	}
	if _, err := supagents.Check(bad); err == nil {
		t.Fatal("Check must fail on unknown target")
	}
	if _, err := supagents.List(bad); err == nil {
		t.Fatal("List must fail on unknown target")
	}
	if _, err := supagents.PlanClean(bad); err == nil {
		t.Fatal("PlanClean must fail on unknown target")
	}
	initRes, err := supagents.InitSource(supagents.InitOptions{
		Stem:    "reviewer.md",
		Scope:   supagents.ScopeProject,
		CWD:     cwd,
		Targets: []string{"claude"},
	})
	if err != nil || filepath.Base(initRes.Path) != "reviewer.md" {
		t.Fatalf("InitSource(reviewer.md) = (%+v, %v), want success with reviewer.md", initRes, err)
	}
	if _, err := supagents.InitSource(supagents.InitOptions{Stem: "BAD.md", Scope: supagents.ScopeProject, CWD: cwd}); err == nil {
		t.Fatal("InitSource(BAD.md) must fail")
	}
}

func TestInitForceNonUTF8AndMissingExplicitSourceDir(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	explicitSrc := filepath.Join(cwd, "nested", "custom-sources")

	// Explicit non-existent SourceDir is created and written cleanly.
	res, err := supagents.InitSource(supagents.InitOptions{
		Stem:      "reviewer",
		Scope:     supagents.ScopeProject,
		CWD:       cwd,
		SourceDir: explicitSrc,
		Targets:   []string{"CLAUDE"},
	})
	if err != nil || res.Path != filepath.Join(explicitSrc, "reviewer.md") {
		t.Fatalf("InitSource(new explicit SourceDir) = (%+v, %v)", res, err)
	}

	// Corrupt/non-UTF-8 regular file passes --force --dry-run and succeeds on real --force.
	if err := os.WriteFile(res.Path, []byte{0xff, 0xfe, 0x00}, 0o600); err != nil {
		t.Fatal(err)
	}
	dryRes, err := supagents.InitSource(supagents.InitOptions{
		Stem:      "reviewer",
		Scope:     supagents.ScopeProject,
		CWD:       cwd,
		SourceDir: explicitSrc,
		Targets:   []string{"CLAUDE"},
		Force:     true,
		DryRun:    true,
	})
	if err != nil || dryRes.Path != res.Path {
		t.Fatalf("InitSource(--force --dry-run on non-UTF-8) = (%+v, %v)", dryRes, err)
	}
	realRes, err := supagents.InitSource(supagents.InitOptions{
		Stem:      "reviewer",
		Scope:     supagents.ScopeProject,
		CWD:       cwd,
		SourceDir: explicitSrc,
		Targets:   []string{"CLAUDE"},
		Force:     true,
	})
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

	dryRes, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd, DryRun: true})
	if err != nil || (dryRes.ErrorCount() == 0 && len(dryRes.FatalErrors) == 0) {
		t.Fatalf("Build --dry-run must fail when .claude is a regular file: err=%v res=%+v", err, dryRes)
	}
	built, err := supagents.Build(supagents.BuildOptions{Scope: supagents.ScopeProject, CWD: cwd})
	if err != nil || (built.ErrorCount() == 0 && len(built.FatalErrors) == 0) || len(built.Written) != 0 {
		t.Fatalf("Build must fail preflight without writing sibling AGY: err=%v res=%+v", err, built)
	}
	if _, err := os.Stat(filepath.Join(cwd, ".agents", "agents", "agent.md")); !os.IsNotExist(err) {
		t.Fatalf("sibling AGY output was written despite broken .claude parent")
	}
}
