// Package targets holds the canonical metadata for all bundled coding-harness targets.
package targets

import (
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v7/internal/frontmatter"
)

const (
	// FormatMarkdown emits YAML frontmatter followed by the Markdown body.
	FormatMarkdown = "markdown"
	// FormatTOML emits TOML with the body stored under BodyKey.
	FormatTOML = "toml"
	// DefaultBodyKey is the default TOML field name for the Markdown body.
	DefaultBodyKey = "developer_instructions"
)

// Spec defines one bundled harness target's compilation defaults and host probe metadata.
type Spec struct {
	Name           string
	GlobalPath     string
	ProjectPath    string
	FilenameSuffix string
	Format         string
	BodyKey        string
	RequiredFields []string
	InitDefaults   func(*yaml.Node)
	Executable     string
	Discovery      []string
}

func setInitStr(m *yaml.Node, k, v string) {
	frontmatter.MapSet(m, frontmatter.StringNode(k), frontmatter.StringNode(v))
}

func setInitBool(m *yaml.Node, k string, v bool) {
	val := "false"
	if v {
		val = "true"
	}
	frontmatter.MapSet(m, frontmatter.StringNode(k), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: val})
}

// Bundled lists all 13 built-in coding-harness targets in canonical alphabetical order.
var Bundled = []Spec{
	{
		Name: "AGY", GlobalPath: "~/.gemini/config/agents", ProjectPath: ".agents/agents",
		InitDefaults: func(m *yaml.Node) { setInitBool(m, "subagent", true); setInitStr(m, "model", "inherit") },
		Executable:   "agy", Discovery: []string{"agent"},
	},
	{
		Name: "CLAUDE", GlobalPath: "~/.claude/agents", ProjectPath: ".claude/agents",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit") },
		Executable:   "claude",
	},
	{
		Name: "CODEX", GlobalPath: "~/.codex/agents", ProjectPath: ".codex/agents",
		FilenameSuffix: ".toml", Format: FormatTOML, RequiredFields: []string{"name", "description"},
		Executable: "codex",
	},
	{
		Name: "COPILOT", GlobalPath: "~/.copilot/agents", ProjectPath: ".github/agents",
		FilenameSuffix: ".agent.md",
		Executable:     "copilot",
	},
	{
		Name: "CURSOR", GlobalPath: "~/.cursor/agents", ProjectPath: ".cursor/agents",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit"); setInitBool(m, "readonly", false) },
		Executable:   "cursor-agent",
	},
	{
		Name: "FACTORY", GlobalPath: "~/.factory/droids", ProjectPath: ".factory/droids",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit") },
		Executable:   "droid",
	},
	{
		Name: "GEMINI", GlobalPath: "~/.gemini/agents", ProjectPath: ".gemini/agents",
		InitDefaults: func(m *yaml.Node) {
			setInitStr(m, "kind", "local")
			frontmatter.MapSet(m, frontmatter.StringNode("tools"), &yaml.Node{
				Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{frontmatter.StringNode("*")},
			})
		},
		Executable: "gemini",
	},
	{
		Name: "GROK", GlobalPath: "~/.grok/agents", ProjectPath: ".grok/agents",
		Executable: "grok", Discovery: []string{"inspect", "--json"},
	},
	{
		Name: "KILO", GlobalPath: "~/.config/kilo/agents", ProjectPath: ".kilo/agents",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "mode", "subagent") },
		Executable:   "kilo",
	},
	{
		Name: "KIRO", GlobalPath: "~/.kiro/agents", ProjectPath: ".kiro/agents",
		Executable: "kiro-cli",
	},
	{
		Name: "OPENCODE", GlobalPath: "~/.config/opencode/agents", ProjectPath: ".opencode/agents",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "mode", "subagent") },
		Executable:   "opencode", Discovery: []string{"debug", "agents", "--standalone"},
	},
	{
		Name: "PI", GlobalPath: "~/.pi/agent/agents", ProjectPath: ".pi/agents",
		Executable: "pi",
	},
	{
		Name: "VIBE", GlobalPath: "~/.vibe/agents", ProjectPath: ".vibe/agents",
		FilenameSuffix: ".toml", Format: FormatTOML, BodyKey: "instructions",
		InitDefaults: func(m *yaml.Node) { setInitStr(m, "agent_type", "subagent") },
		Executable:   "vibe",
	},
}

// ByName returns the bundled target specification matching name (case-insensitive).
func ByName(name string) (Spec, bool) {
	upper := strings.ToUpper(name)
	for _, spec := range Bundled {
		if spec.Name == upper {
			return spec, true
		}
	}
	return Spec{}, false
}

// InitDefaults returns a fresh YAML mapping populated with scaffold boilerplate for name.
func InitDefaults(name string) *yaml.Node {
	m := frontmatter.NewMapping()
	if spec, ok := ByName(name); ok && spec.InitDefaults != nil {
		spec.InitDefaults(m)
	}
	return m
}
