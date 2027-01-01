package supagents_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	supagents "github.com/fmind/supagents/v7"
	"github.com/fmind/supagents/v7/internal/frontmatter"
)

func parseSkillFrontmatter(t *testing.T, path string) (map[string]any, string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	fmText, body, err := frontmatter.Split(text)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	node, err := frontmatter.ParseMapping(fmText)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var fm map[string]any
	if err := node.Decode(&fm); err != nil {
		t.Fatalf("%s: decode: %v", path, err)
	}
	return fm, body
}

func assertSkillContract(t *testing.T, path, expectedName string, requireLicense bool) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(raw), "\n"); lines > 500 {
		t.Errorf("%s has %d lines (> 500)", path, lines)
	}
	fm, body := parseSkillFrontmatter(t, path)
	wantKeys := 2
	forbidden := []string{"license", "metadata", "allowed-tools", "compatibility", "disable-model-invocation"}
	if requireLicense {
		wantKeys = 3
		forbidden = forbidden[1:]
		if fm["license"] != "MIT" {
			t.Errorf("%s: license = %v, want MIT", path, fm["license"])
		}
	}
	if len(fm) != wantKeys {
		t.Errorf("%s: frontmatter has %d keys (%v), want %d", path, len(fm), fm, wantKeys)
	}
	for _, key := range forbidden {
		if _, exists := fm[key]; exists {
			t.Errorf("%s: forbidden frontmatter key %q", path, key)
		}
	}
	if fm["name"] != expectedName {
		t.Errorf("%s: name = %v, want %s", path, fm["name"], expectedName)
	}
	desc, _ := fm["description"].(string)
	if strings.TrimSpace(desc) == "" || len(desc) > 180 {
		t.Errorf("%s: description length %d out of [1,180]", path, len(desc))
	}
	return body
}

func TestUserSkillContract(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir("skills")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if !slices.Equal(names, []string{"supagents"}) {
		t.Fatalf("skills dirs = %v, want [supagents]", names)
	}
	skillPath := filepath.Join("skills", "supagents", "SKILL.md")
	raw, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(raw), "\n"); lines > 110 {
		t.Errorf("skills/supagents/SKILL.md has %d lines (> 110)", lines)
	}
	body := assertSkillContract(t, skillPath, "supagents", true)
	if regexp.MustCompile(`\]\([^)]*\.\./`).MatchString(body) {
		t.Error("skills/supagents/SKILL.md must not contain ../ links")
	}
}

func TestRepoMaintainerSkills(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(filepath.Join(".agents", "skills"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"harnesses", "release"}) {
		t.Fatalf(".agents/skills dirs = %v, want [harnesses release]", names)
	}
	for _, name := range names {
		assertSkillContract(t, filepath.Join(".agents", "skills", name, "SKILL.md"), name, false)
	}
}

func TestPluginManifests(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatalf("missing plugin.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("invalid JSON in plugin.json: %v", err)
	}

	version, _ := m["version"].(string)
	if version == "" {
		t.Fatal("plugin.json missing version")
	}
	if tag := os.Getenv("SUPAGENTS_RELEASE_TAG"); tag != "" {
		want := strings.TrimPrefix(tag, "v")
		if version != want {
			t.Fatalf("plugin.json version %q != release tag %q", version, tag)
		}
	}
	checks := map[string]string{
		"$schema":     "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
		"name":        "supagents",
		"description": "Maintain shared subagent instructions across AI coding tools.",
		"homepage":    "https://github.com/fmind/supagents",
		"repository":  "https://github.com/fmind/supagents",
		"license":     "MIT",
	}
	for k, want := range checks {
		if m[k] != want {
			t.Errorf("plugin.json %s = %v, want %q", k, m[k], want)
		}
	}
	if kw, ok := m["keywords"].([]any); !ok || len(kw) == 0 {
		t.Errorf("plugin.json keywords must be a non-empty array, got %v", m["keywords"])
	}
	for _, removed := range []string{".claude-plugin/plugin.json", ".claude-plugin/marketplace.json", "gemini-extension.json"} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Errorf("legacy manifest %s should be removed", removed)
		}
	}
}

func TestDocumentedReviewerCompilesForAllTargets(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	examplesDir, err := filepath.Abs("examples")
	if err != nil {
		t.Fatal(err)
	}
	ws := supagents.Workspace{
		Scope:     supagents.ScopeProject,
		Config:    supagents.DefaultConfig(),
		CWD:       cwd,
		SourceDir: examplesDir,
	}
	res, err := ws.Build(t.Context(), supagents.BuildOptions{Strict: true})
	if err != nil || !res.OK(true) {
		t.Fatalf("examples/reviewer.md failed to compile cleanly: err=%v res=%+v", err, res)
	}
	if len(res.Plans) != 13 {
		t.Fatalf("got %d plans, want 13", len(res.Plans))
	}
	for _, p := range res.Plans {
		switch p.TargetName {
		case "CODEX":
			var parsed map[string]any
			if err := toml.Unmarshal([]byte(p.Rendered), &parsed); err != nil {
				t.Fatalf("CODEX TOML invalid: %v\n%s", err, p.Rendered)
			}
			if parsed["sandbox_mode"] != "read-only" {
				t.Fatalf("unexpected sandbox_mode: %v", parsed["sandbox_mode"])
			}
			body, _ := parsed["developer_instructions"].(string)
			if strings.TrimSpace(body) != strings.TrimSpace(p.Source.Body) {
				t.Fatalf("CODEX body mismatch")
			}
		case "VIBE":
			var parsed map[string]any
			if err := toml.Unmarshal([]byte(p.Rendered), &parsed); err != nil {
				t.Fatalf("VIBE TOML invalid: %v\n%s", err, p.Rendered)
			}
			if parsed["agent_type"] != "subagent" {
				t.Fatalf("unexpected VIBE agent_type: %v", parsed["agent_type"])
			}
			body, _ := parsed["instructions"].(string)
			if strings.TrimSpace(body) != strings.TrimSpace(p.Source.Body) {
				t.Fatalf("VIBE body mismatch")
			}
		default:
			_, body, err := frontmatter.Split(p.Rendered)
			if err != nil {
				t.Fatalf("%s frontmatter split: %v", p.TargetName, err)
			}
			if strings.TrimSpace(body) != strings.TrimSpace(p.Source.Body) {
				t.Fatalf("%s body mismatch", p.TargetName)
			}
		}
	}
	checked, err := ws.Check(t.Context())
	if err != nil || !checked.OK(true) {
		t.Fatalf("expected idempotent check, err=%v got %+v", err, checked)
	}
}
