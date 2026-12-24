package supagents_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	supagents "github.com/fmind/supagents/v4"
)

func TestDefaultTargets(t *testing.T) {
	t.Parallel()
	cfg := supagents.DefaultConfig()
	want := []string{"AGY", "CLAUDE", "CODEX", "COPILOT", "CURSOR", "FACTORY", "GEMINI", "GROK", "KILO", "KIRO", "OPENCODE", "PI", "VIBE"}
	if diff := cmp.Diff(want, cfg.TargetNames()); diff != "" {
		t.Fatalf("TargetNames diff (-want +got):\n%s", diff)
	}
	copilot, _ := cfg.Target("copilot")
	if copilot.FilenameSuffix != ".agent.md" {
		t.Errorf("COPILOT suffix = %q, want .agent.md", copilot.FilenameSuffix)
	}
	codex, _ := cfg.Target("CODEX")
	if codex.Format != supagents.FormatTOML || codex.FilenameSuffix != ".toml" || codex.BodyKey != "developer_instructions" {
		t.Errorf("CODEX = %+v, want TOML .toml developer_instructions", codex)
	}
	vibe, _ := cfg.Target("VIBE")
	if vibe.Format != supagents.FormatTOML || vibe.FilenameSuffix != ".toml" || vibe.BodyKey != "instructions" {
		t.Errorf("VIBE = %+v, want TOML .toml instructions", vibe)
	}
	factory, _ := cfg.Target("FACTORY")
	if factory.ProjectPath != ".factory/droids" || factory.GlobalPath != "~/.factory/droids" {
		t.Errorf("FACTORY = %+v, unexpected paths", factory)
	}
	kiro, _ := cfg.Target("KIRO")
	if kiro.ProjectPath != ".kiro/agents" || kiro.GlobalPath != "~/.kiro/agents" {
		t.Errorf("KIRO = %+v, unexpected paths", kiro)
	}
}

func TestConfigTargetsReturnsDefensiveClone(t *testing.T) {
	t.Parallel()
	cfg := supagents.DefaultConfig()
	all := cfg.Targets()
	if len(all) != 13 {
		t.Fatalf("len(Targets()) = %d, want 13", len(all))
	}
	all["CLAUDE"] = supagents.TargetConfig{GlobalPath: "/mutated", ProjectPath: ".mutated"}
	delete(all, "CODEX")

	claude, ok := cfg.Target("CLAUDE")
	if !ok || claude.GlobalPath != "~/.claude/agents" {
		t.Fatalf("Config mutated through Targets() map: %+v", claude)
	}
	if _, ok := cfg.Target("CODEX"); !ok {
		t.Fatal("deleting from Targets() map removed CODEX from Config")
	}
}

func TestLoadConfigOverridesAndValidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("targets:\n  claude:\n    global_path: /custom/claude\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := supagents.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	claude, _ := cfg.Target("CLAUDE")
	if claude.GlobalPath != "/custom/claude" || claude.ProjectPath != ".claude/agents" {
		t.Fatalf("unexpected CLAUDE config: %+v", claude)
	}
	if cfg.IsExplicitProject("CLAUDE") {
		t.Fatal("global_path override must not mark project_path explicit")
	}

	projPath := filepath.Join(dir, "proj.yaml")
	if err := os.WriteFile(projPath, []byte("targets:\n  claude:\n    project_path: .claude/agents\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	projCfg, err := supagents.LoadConfig(projPath)
	if err != nil || !projCfg.IsExplicitProject("CLAUDE") {
		t.Fatalf("expected explicit project target, err=%v", err)
	}

	badCases := []struct {
		name string
		yaml string
		want string
	}{
		{"collision", "targets:\n  claude:\n    project_path: .a\n  CLAUDE:\n    project_path: .b\n", "duplicate"},
		{"non_mapping", "- a\n- b\n", "mapping"},
		{"unknown_top", "foo: bar\n", "unknown top-level"},
		{"bad_target_val", "targets:\n  claude: nope\n", "mapping"},
		{"bad_format", "targets:\n  CLAUDE:\n    format: xml\n", "format"},
		{"bad_suffix", "targets:\n  CLAUDE:\n    filename_suffix: /bad\n", "filename_suffix"},
		{"empty_path", "targets:\n  CLAUDE:\n    project_path: \"\"\n", "non-empty"},
		{"alias", "targets:\n  a: &a\n    global_path: ~/.a\n    project_path: .a\n  b: *a\n", "aliases"},
		{"non_alpha_name", "targets:\n  \"123\":\n    global_path: ~/.x\n    project_path: .x\n", "uppercase form"},
		{"missing_pair", "targets:\n  MYTOOL:\n    global_path: ~/.my\n", "requires both"},
		{"multi_doc", "targets: {}\n---\nextra: true\n", "single YAML document"},
		{"empty_suffix", "targets:\n  CODEX:\n    filename_suffix: \"\"\n", "filename_suffix"},
		{"dot_suffix", "targets:\n  CLAUDE:\n    filename_suffix: \".\"\n", "filename_suffix"},
		{"dotdot_suffix", "targets:\n  CLAUDE:\n    filename_suffix: \"..\"\n", "filename_suffix"},
		{"empty_format", "targets:\n  CODEX:\n    format: \"\"\n", "format"},
		{"duplicate_top_targets", "targets:\n  CLAUDE:\n    project_path: .a\ntargets:\n  CODEX:\n    project_path: .b\n", "duplicate"},
		{"control_chars_path", "targets:\n  CLAUDE:\n    project_path: \".a\\x1b[31m\"\n", "control"},
		{"control_chars_target_name", "targets:\n  \"EVIL\\nTOOL\":\n    global_path: ~/.e\n    project_path: .e\n", "control"},
		{"whitespace_target_name", "targets:\n  \" BAD\":\n    global_path: ~/.e\n    project_path: .e\n", "whitespace"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(dir, tc.name+".yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := supagents.LoadConfig(p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestLoadConfigDefaultBrokenSymlink(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	cfgDir := filepath.Join(xdg, "supagents")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(xdg, "missing.yaml"), filepath.Join(cfgDir, "config.yaml"))
	if _, err := supagents.LoadConfig(""); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("expected non-regular config error, got %v", err)
	}

	dirCfg := t.TempDir()
	if _, err := supagents.LoadConfig(dirCfg); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("expected non-regular explicit config error, got %v", err)
	}
}

func TestDetectScope(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := supagents.DetectScope(dir); got != supagents.ScopeGlobal {
		t.Fatalf("empty dir scope = %q, want global", got)
	}
	agents := filepath.Join(dir, ".agents")
	if err := os.Mkdir(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := supagents.DetectScope(dir); got != supagents.ScopeGlobal {
		t.Fatalf(".agents without supagents scope = %q, want global", got)
	}
	sup := filepath.Join(agents, "supagents")
	symlinkOrSkip(t, filepath.Join(dir, "missing"), sup)
	if got := supagents.DetectScope(dir); got != supagents.ScopeProject {
		t.Fatalf("broken symlink scope = %q, want project", got)
	}
}

func TestDetectScopeFailClosed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	regularFile := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(regularFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, regularFile, filepath.Join(dir, ".agents"))
	if got := supagents.DetectScope(dir); got != supagents.ScopeProject {
		t.Fatalf("symlink to regular file .agents scope = %q, want project", got)
	}

	if runtime.GOOS == "windows" {
		t.Skip("Windows does not enforce POSIX 0o000 directory permissions")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory mode 0o000 permissions")
	}
	unreadable := t.TempDir()
	agentsDir := filepath.Join(unreadable, ".agents")
	if err := os.Mkdir(agentsDir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(agentsDir, 0o700) })
	if got := supagents.DetectScope(unreadable); got != supagents.ScopeProject {
		t.Fatalf("unreadable .agents scope = %q, want project", got)
	}
}

func TestOutputDirLazyHomeExpansion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	tc := supagents.TargetConfig{GlobalPath: "~/.foo", ProjectPath: ".foo"}
	got, err := supagents.OutputDir(tc, supagents.ScopeGlobal, t.TempDir())
	if err != nil || got != filepath.Join(home, ".foo") {
		t.Fatalf("global OutputDir = (%q, %v)", got, err)
	}
}

func TestInvalidScopeAndTargetNameFailClosed(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	tc := supagents.TargetConfig{GlobalPath: "~/.foo", ProjectPath: ".foo"}
	for _, bad := range []supagents.Scope{"PROJECT", "local", "global "} {
		if _, err := supagents.ScopeRootDir(bad, cwd); err == nil {
			t.Errorf("ScopeRootDir(%q) should fail", bad)
		}
		if _, err := supagents.SourceRoot(bad, cwd); err == nil {
			t.Errorf("SourceRoot(%q) should fail", bad)
		}
		if _, err := supagents.OutputDir(tc, bad, cwd); err == nil {
			t.Errorf("OutputDir(%q) should fail", bad)
		}
	}
	for _, badName := range []string{"EVIL\nTOOL", "BAD NAME", " CLAUDE", "CLAUDE\x1b"} {
		if _, err := supagents.NewConfig(map[string]supagents.TargetConfig{
			badName: {GlobalPath: "~/.x", ProjectPath: ".x"},
		}, nil); err == nil {
			t.Errorf("NewConfig(%q) should fail", badName)
		}
	}
}
