package supagents_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	supagents "github.com/fmind/supagents/v7"
)

func TestDefaultTargets(t *testing.T) {
	t.Parallel()
	cfg := supagents.DefaultConfig()
	want := []string{"AGY", "CLAUDE", "CODEX", "COPILOT", "CURSOR", "FACTORY", "GEMINI", "GROK", "KILO", "KIRO", "OPENCODE", "PI", "VIBE"}
	if !slices.Equal(want, cfg.TargetNames()) {
		t.Fatalf("TargetNames = %v, want %v", cfg.TargetNames(), want)
	}
	copilot, _ := cfg.Target("copilot")
	if copilot.FilenameSuffix != ".agent.md" {
		t.Errorf("COPILOT suffix = %q, want .agent.md", copilot.FilenameSuffix)
	}
	codex, _ := cfg.Target("CODEX")
	if codex.Format != supagents.FormatTOML || codex.FilenameSuffix != ".toml" || codex.BodyKey != "developer_instructions" || !slices.Equal(codex.RequiredFields, []string{"name", "description"}) {
		t.Errorf("CODEX = %+v, want TOML .toml developer_instructions [name description]", codex)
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

	// Verify explicit project_path in config permits a symlinked output dir, while global-only override refuses it.
	if runtime.GOOS != "windows" {
		base := t.TempDir()
		realOut := filepath.Join(base, "real-out")
		if err := os.MkdirAll(realOut, 0o700); err != nil {
			t.Fatal(err)
		}
		repo := filepath.Join(base, "repo")
		if err := os.MkdirAll(filepath.Join(repo, ".claude"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realOut, filepath.Join(repo, ".claude", "agents")); err != nil {
			t.Fatal(err)
		}
		srcDir := filepath.Join(repo, ".agents", "supagents")
		if err := os.MkdirAll(srcDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\nCLAUDE: {}\n---\nBody.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		globalOnlyRes, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || globalOnlyRes.ErrorCount() == 0 {
			t.Fatalf("global_path-only override must refuse symlinked project output dir: err=%v res=%+v", err, globalOnlyRes)
		}
		projPath := filepath.Join(dir, "proj.yaml")
		if err := os.WriteFile(projPath, []byte("targets:\n  claude:\n    project_path: .claude/agents\n    allow_symlink_project_dir: true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		projCfg, err := supagents.LoadConfig(projPath)
		if err != nil {
			t.Fatalf("LoadConfig(proj.yaml): %v", err)
		}
		// Inside-scope explicit symlink target fails EscapesScope only when escaping; here realOut is outside repo so check stays rejected.
		inScopeOut := filepath.Join(repo, "shared-agents")
		if err := os.MkdirAll(inScopeOut, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(repo, ".claude", "agents"))
		if err := os.Symlink(inScopeOut, filepath.Join(repo, ".claude", "agents")); err != nil {
			t.Fatal(err)
		}
		globalInScope, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: repo}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || globalInScope.ErrorCount() == 0 {
			t.Fatalf("global_path-only override must refuse in-scope symlinked project dir: err=%v res=%+v", err, globalInScope)
		}
		// Round-tripping through NewConfig(projCfg.Targets()) must preserve AllowSymlinkProjectDir faithfully.
		roundTripped, err := supagents.NewConfig(projCfg.Targets())
		if err != nil {
			t.Fatalf("NewConfig(projCfg.Targets()): %v", err)
		}
		explicitInScope, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: roundTripped, CWD: repo}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || !explicitInScope.OK(true) || len(explicitInScope.Written) != 1 {
			t.Fatalf("allow_symlink_project_dir should allow in-scope symlinked project dir after NewConfig round-trip: err=%v res=%+v", err, explicitInScope)
		}
		// Custom relative project target without AllowSymlinkProjectDir refuses in-scope symlinks.
		customRelCfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{
			"CLAUDE": {ProjectPath: ".claude/agents"},
		})
		if err != nil {
			t.Fatal(err)
		}
		deniedRel, err := (supagents.Workspace{Scope: supagents.ScopeProject, Config: customRelCfg, CWD: repo}).Build(t.Context(), supagents.BuildOptions{})
		if err != nil || deniedRel.ErrorCount() == 0 {
			t.Fatalf("target without AllowSymlinkProjectDir must refuse in-scope symlink: err=%v res=%+v", err, deniedRel)
		}
	}

	// Project-only custom target and required_fields parse cleanly.
	customPath := filepath.Join(dir, "custom-proj-only.yaml")
	customYAML := "targets:\n  LOCALONLY:\n    project_path: .localonly/agents\n    required_fields: [name, team]\n"
	if err := os.WriteFile(customPath, []byte(customYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	customCfg, err := supagents.LoadConfig(customPath)
	if err != nil {
		t.Fatalf("LoadConfig(project-only custom target) failed: %v", err)
	}
	localOnly, ok := customCfg.Target("LOCALONLY")
	if !ok || localOnly.ProjectPath != ".localonly/agents" || localOnly.GlobalPath != "" || !slices.Equal(localOnly.RequiredFields, []string{"name", "team"}) {
		t.Fatalf("unexpected LOCALONLY target: ok=%v tc=%+v", ok, localOnly)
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
		{"missing_both_paths", "targets:\n  MYTOOL: {}\n", "at least one of global_path or project_path"},
		{"bad_required_fields_type", "targets:\n  CLAUDE:\n    required_fields: name\n", "required_fields"},
		{"bad_required_fields_entry", "targets:\n  CLAUDE:\n    required_fields: [\"bad field\"]\n", "required_fields"},
		{"bad_allow_symlink_type", "targets:\n  CLAUDE:\n    allow_symlink_project_dir: \"true\"\n", "allow_symlink_project_dir"},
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

func TestUserConfigPathIgnoresRelativeXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", ".relative-config")

	got, err := supagents.UserConfigPath()
	want := filepath.Join(home, ".config", "supagents", "config.yaml")
	if err != nil || got != want {
		t.Fatalf("UserConfigPath(relative XDG) = (%q, %v), want (%q, nil)", got, err, want)
	}

	absXDG := filepath.Join(home, "custom-xdg")
	t.Setenv("XDG_CONFIG_HOME", absXDG)
	gotAbs, err := supagents.UserConfigPath()
	wantAbs := filepath.Join(absXDG, "supagents", "config.yaml")
	if err != nil || gotAbs != wantAbs {
		t.Fatalf("UserConfigPath(abs XDG) = (%q, %v), want (%q, nil)", gotAbs, err, wantAbs)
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

	if runtime.GOOS != "windows" {
		escDir := t.TempDir()
		outside := t.TempDir()
		symlinkOrSkip(t, outside, filepath.Join(escDir, ".agents"))
		if got := supagents.DetectScope(escDir); got != supagents.ScopeProject {
			t.Fatalf("escaping symlink .agents scope = %q, want project", got)
		}
		uncDir := t.TempDir()
		symlinkOrSkip(t, "//attacker.example/share", filepath.Join(uncDir, ".agents"))
		if got := supagents.DetectScope(uncDir); got != supagents.ScopeProject {
			t.Fatalf("UNC symlink .agents scope = %q, want project", got)
		}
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

func TestTargetConfigValidateIsPureAndLazyHomeExpansion(t *testing.T) {
	tc := supagents.TargetConfig{GlobalPath: "~/.foo", ProjectPath: ".foo"}
	if err := tc.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if tc.FilenameSuffix != "" || tc.Format != "" || tc.BodyKey != "" {
		t.Fatalf("Validate mutated receiver: %+v", tc)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := supagents.NewConfig(map[string]supagents.TargetConfig{"FOO": tc})
	if err != nil {
		t.Fatalf("NewConfig failed: %v", err)
	}
	foo, ok := cfg.Target("FOO")
	if !ok || foo.FilenameSuffix != ".md" || foo.Format != supagents.FormatMarkdown || foo.BodyKey != "developer_instructions" {
		t.Fatalf("NewConfig did not fill defaults: ok=%v foo=%+v", ok, foo)
	}
	srcDir := filepath.Join(home, ".agents", "supagents")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "agent.md"), []byte("---\nname: agent\nFOO: {}\n---\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	listed, err := (supagents.Workspace{Scope: supagents.ScopeGlobal, Config: cfg, CWD: t.TempDir()}).List(t.Context())
	if err != nil || len(listed.Plans) != 1 || listed.Plans[0].OutputPath != filepath.Join(home, ".foo", "agent.md") {
		t.Fatalf("global List = (err=%v, plans=%+v)", err, listed.Plans)
	}
}

func TestInvalidScopeAndTargetNameFailClosed(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	for _, bad := range []supagents.Scope{"PROJECT", "local", "global "} {
		ws := supagents.Workspace{Scope: bad, CWD: cwd}
		if _, err := ws.SourceRoot(); err == nil {
			t.Errorf("SourceRoot(%q) should fail", bad)
		}
		if _, err := ws.List(t.Context()); err == nil {
			t.Errorf("List(%q) should fail", bad)
		}
	}
	for _, badName := range []string{"EVIL\nTOOL", "BAD NAME", " CLAUDE", "CLAUDE\x1b"} {
		if _, err := supagents.NewConfig(map[string]supagents.TargetConfig{
			badName: {GlobalPath: "~/.x", ProjectPath: ".x"},
		}); err == nil {
			t.Errorf("NewConfig(%q) should fail", badName)
		}
	}
}

func TestTargetConfigValidateAndNewConfigRejectInvalidFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		tc   supagents.TargetConfig
		want string
	}{
		{"suffix_slash", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: "/bad"}, "filename_suffix"},
		{"suffix_no_dot", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: "md"}, "filename_suffix"},
		{"suffix_dot", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: "."}, "filename_suffix"},
		{"suffix_dotdot", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: ".."}, "filename_suffix"},
		{"suffix_glob", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: ".a*b"}, "filename_suffix"},
		{"suffix_escape", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: ".md\x1b"}, "filename_suffix"},
		{"suffix_nul", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", FilenameSuffix: ".a\x00b"}, "filename_suffix"},
		{"format_xml", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", Format: "xml"}, "format"},
		{"format_json", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", Format: "json"}, "format"},
		{"body_key_spaces", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", BodyKey: "   "}, "body_key"},
		{"body_key_newline", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", BodyKey: "body\nkey"}, "body_key"},
		{"body_key_escape", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".x", BodyKey: "key\x1b"}, "body_key"},
		{"global_spaces", supagents.TargetConfig{GlobalPath: "   ", ProjectPath: ".x"}, "global_path"},
		{"global_escape", supagents.TargetConfig{GlobalPath: "~/.x\x1b", ProjectPath: ".x"}, "global_path"},
		{"global_nul", supagents.TargetConfig{GlobalPath: "~/.x\x00", ProjectPath: ".x"}, "global_path"},
		{"project_spaces", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: "   "}, "project_path"},
		{"project_escape", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".a\x1b"}, "project_path"},
		{"project_nul", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: ".a\x00"}, "project_path"},
		{"global_unc", supagents.TargetConfig{GlobalPath: "//attacker.example/share", ProjectPath: ".x"}, "global_path"},
		{"project_unc", supagents.TargetConfig{GlobalPath: "~/.x", ProjectPath: `\\attacker.example\share`}, "project_path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.tc.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate() err = %v, want substring %q", err, tc.want)
			}
			_, err := supagents.NewConfig(map[string]supagents.TargetConfig{"CUSTOM": tc.tc})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("NewConfig() err = %v, want substring %q", err, tc.want)
			}
			if _, ok := errors.AsType[*supagents.ConfigError](err); !ok {
				t.Errorf("NewConfig() err type = %T, want *supagents.ConfigError", err)
			}
		})
	}
}

func TestConfigValidateTargetsAndErrUnknownTarget(t *testing.T) {
	t.Parallel()
	cfg := supagents.DefaultConfig()
	if err := cfg.ValidateTargets(nil); err != nil {
		t.Fatalf("ValidateTargets(nil) = %v, want nil", err)
	}
	if err := cfg.ValidateTargets([]string{"claude", "CODEX", "CLAUDE"}); err != nil {
		t.Fatalf("ValidateTargets(valid) = %v, want nil", err)
	}
	err := cfg.ValidateTargets([]string{"typo", "claude", "alpha", "TYPO"})
	if !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Fatalf("ValidateTargets(unknown) err = %v, want errors.Is ErrUnknownTarget", err)
	}
	if !strings.Contains(err.Error(), "unknown target(s): ALPHA, TYPO. Known:") {
		t.Fatalf("ValidateTargets(unknown) err = %q, unexpected message", err.Error())
	}

	cwd := t.TempDir()
	ws := supagents.Workspace{Scope: supagents.ScopeProject, Config: cfg, CWD: cwd, Targets: []string{"NO_SUCH_TARGET"}}
	if _, err := ws.Build(t.Context(), supagents.BuildOptions{}); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Errorf("Build err = %v, want ErrUnknownTarget", err)
	}
	if _, err := ws.Check(t.Context()); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Errorf("Check err = %v, want ErrUnknownTarget", err)
	}
	if _, err := ws.List(t.Context()); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Errorf("List err = %v, want ErrUnknownTarget", err)
	}
	if _, err := ws.PlanClean(t.Context()); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Errorf("PlanClean err = %v, want ErrUnknownTarget", err)
	}
	if _, err := ws.Init(t.Context(), "reviewer", supagents.InitOptions{}); !errors.Is(err, supagents.ErrUnknownTarget) {
		t.Errorf("Init err = %v, want ErrUnknownTarget", err)
	}
}
