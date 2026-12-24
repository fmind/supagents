package supagents

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v4/internal/frontmatter"
	"github.com/fmind/supagents/v4/internal/fsutil"
)

// Scope selects whether outputs target the current project or the user's home.
type Scope string

const (
	// ScopeGlobal writes under the user's home directory (~/.agents/supagents).
	ScopeGlobal Scope = "global"
	// ScopeProject writes under the current working directory (./.agents/supagents).
	ScopeProject Scope = "project"
)

// OutputFormat specifies how a target serializes its generated agent file.
type OutputFormat string

const (
	// FormatMarkdown emits YAML frontmatter followed by the Markdown body.
	FormatMarkdown OutputFormat = "markdown"
	// FormatTOML emits TOML with the body stored under BodyKey.
	FormatTOML OutputFormat = "toml"
)

const (
	// GlobalSourcePath is the default global source root (tilde-unexpanded).
	GlobalSourcePath = "~/.agents/supagents"
	// ProjectSourcePath is the default project source root relative to cwd.
	ProjectSourcePath = ".agents/supagents"
	defaultBodyKey    = "developer_instructions"
)

// ConfigError reports an invalid or unreadable supagents configuration file.
type ConfigError struct {
	Message string
	Err     error
}

func (e *ConfigError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *ConfigError) Unwrap() error { return e.Err }

// TargetConfig describes one harness target's output directories and format.
// Paths are stored as written (tildes preserved) and expanded at use time so
// $HOME overrides stay effective.
type TargetConfig struct {
	GlobalPath     string
	ProjectPath    string
	FilenameSuffix string
	Format         OutputFormat
	BodyKey        string
}

type targetSpec struct {
	name           string
	globalPath     string
	projectPath    string
	filenameSuffix string
	format         OutputFormat
	bodyKey        string
	requiredFields []string
	initDefaults   func(*yaml.Node)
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

var bundledTargets = []targetSpec{
	{
		name: "AGY", globalPath: "~/.gemini/config/agents", projectPath: ".agents/agents",
		initDefaults: func(m *yaml.Node) { setInitBool(m, "subagent", true); setInitStr(m, "model", "inherit") },
	},
	{
		name: "CLAUDE", globalPath: "~/.claude/agents", projectPath: ".claude/agents",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit") },
	},
	{
		name: "CODEX", globalPath: "~/.codex/agents", projectPath: ".codex/agents",
		filenameSuffix: ".toml", format: FormatTOML, requiredFields: []string{"name", "description"},
	},
	{name: "COPILOT", globalPath: "~/.copilot/agents", projectPath: ".github/agents", filenameSuffix: ".agent.md"},
	{
		name: "CURSOR", globalPath: "~/.cursor/agents", projectPath: ".cursor/agents",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit"); setInitBool(m, "readonly", false) },
	},
	{
		name: "FACTORY", globalPath: "~/.factory/droids", projectPath: ".factory/droids",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "model", "inherit") },
	},
	{
		name: "GEMINI", globalPath: "~/.gemini/agents", projectPath: ".gemini/agents",
		initDefaults: func(m *yaml.Node) {
			setInitStr(m, "kind", "local")
			frontmatter.MapSet(m, frontmatter.StringNode("tools"), &yaml.Node{
				Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{frontmatter.StringNode("*")},
			})
		},
	},
	{name: "GROK", globalPath: "~/.grok/agents", projectPath: ".grok/agents"},
	{
		name: "KILO", globalPath: "~/.config/kilo/agents", projectPath: ".kilo/agents",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "mode", "subagent") },
	},
	{name: "KIRO", globalPath: "~/.kiro/agents", projectPath: ".kiro/agents"},
	{
		name: "OPENCODE", globalPath: "~/.config/opencode/agents", projectPath: ".opencode/agents",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "mode", "subagent") },
	},
	{name: "PI", globalPath: "~/.pi/agent/agents", projectPath: ".pi/agents"},
	{
		name: "VIBE", globalPath: "~/.vibe/agents", projectPath: ".vibe/agents",
		filenameSuffix: ".toml", format: FormatTOML, bodyKey: "instructions",
		initDefaults: func(m *yaml.Node) { setInitStr(m, "agent_type", "subagent") },
	},
}

func targetSpecByName(name string) (targetSpec, bool) {
	upper := strings.ToUpper(name)
	for _, spec := range bundledTargets {
		if spec.name == upper {
			return spec, true
		}
	}
	return targetSpec{}, false
}

func targetRequiredFields(name string) []string {
	spec, ok := targetSpecByName(name)
	if !ok {
		return nil
	}
	return spec.requiredFields
}

func targetInitDefaults(name string) *yaml.Node {
	m := frontmatter.NewMapping()
	if spec, ok := targetSpecByName(name); ok && spec.initDefaults != nil {
		spec.initDefaults(m)
	}
	return m
}

func validateScope(scope Scope) error {
	if scope != ScopeProject && scope != ScopeGlobal {
		return fmt.Errorf("invalid scope %q (expected %q or %q)", scope, ScopeProject, ScopeGlobal)
	}
	return nil
}

func validateTargetName(name string) error {
	if strings.TrimSpace(name) != name || fsutil.HasControlChars(name) || strings.ContainsFunc(name, unicode.IsSpace) {
		return errors.New("target names must not contain whitespace or control characters")
	}
	if !hasUppercaseForm(name) {
		return errors.New("target names must contain a letter with an uppercase form")
	}
	return nil
}

func validateTargetPath(value, fieldName string) error {
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%s must be a non-empty path without NUL characters", fieldName)
	}
	if fsutil.HasControlChars(value) {
		return fmt.Errorf("%s must not contain control characters", fieldName)
	}
	return nil
}

func validateFilenameSuffix(suffix string) error {
	if !strings.HasPrefix(suffix, ".") ||
		suffix == "." ||
		suffix == ".." ||
		strings.ContainsAny(suffix, `/\*?[]`+"\x00") ||
		fsutil.HasControlChars(suffix) {
		return errors.New("filename_suffix must be an extension without separators, globs, or control characters")
	}
	return nil
}

func validateFormat(format OutputFormat) error {
	if format != FormatMarkdown && format != FormatTOML {
		return errors.New("format must be one of [markdown toml]")
	}
	return nil
}

func validateBodyKey(bodyKey string) error {
	if strings.TrimSpace(bodyKey) == "" || fsutil.HasControlChars(bodyKey) {
		return errors.New("body_key must be a non-empty string without control characters")
	}
	return nil
}

// Validate checks all invariants on tc and fills zero-valued optional defaults.
func (tc *TargetConfig) Validate() error {
	if err := validateTargetPath(tc.GlobalPath, "global_path"); err != nil {
		return err
	}
	if err := validateTargetPath(tc.ProjectPath, "project_path"); err != nil {
		return err
	}
	if tc.FilenameSuffix == "" {
		tc.FilenameSuffix = ".md"
	}
	if err := validateFilenameSuffix(tc.FilenameSuffix); err != nil {
		return err
	}
	if tc.Format == "" {
		tc.Format = FormatMarkdown
	}
	if err := validateFormat(tc.Format); err != nil {
		return err
	}
	if tc.BodyKey == "" {
		tc.BodyKey = defaultBodyKey
	}
	return validateBodyKey(tc.BodyKey)
}

// DefaultTargets returns a fresh copy of the 13 bundled target definitions.
func DefaultTargets() map[string]TargetConfig {
	out := make(map[string]TargetConfig, len(bundledTargets))
	for _, spec := range bundledTargets {
		suffix := spec.filenameSuffix
		if suffix == "" {
			suffix = ".md"
		}
		format := spec.format
		if format == "" {
			format = FormatMarkdown
		}
		bodyKey := spec.bodyKey
		if bodyKey == "" {
			bodyKey = defaultBodyKey
		}
		out[spec.name] = TargetConfig{
			GlobalPath:     spec.globalPath,
			ProjectPath:    spec.projectPath,
			FilenameSuffix: suffix,
			Format:         format,
			BodyKey:        bodyKey,
		}
	}
	return out
}

// Config holds validated target definitions and tracks targets whose project_path
// was explicitly configured by the user.
type Config struct {
	targets         map[string]TargetConfig
	explicitProject map[string]bool
}

// NewConfig constructs a validated immutable Config from targets.
func NewConfig(targets map[string]TargetConfig, explicitProject map[string]bool) (*Config, error) {
	defaults := DefaultTargets()
	norm := make(map[string]TargetConfig, len(targets))
	explicit := make(map[string]bool, len(explicitProject))
	for k, v := range explicitProject {
		if v {
			explicit[strings.ToUpper(k)] = true
		}
	}
	for k, tc := range targets {
		if err := validateTargetName(k); err != nil {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: %v", err)}
		}
		upper := strings.ToUpper(k)
		if _, dup := norm[upper]; dup {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: duplicate target name after normalization: %q", upper)}
		}
		if err := tc.Validate(); err != nil {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: %v", err)}
		}
		norm[upper] = tc
		if def, ok := defaults[upper]; !ok || tc.ProjectPath != def.ProjectPath {
			explicit[upper] = true
		}
	}
	return &Config{targets: norm, explicitProject: explicit}, nil
}

// DefaultConfig returns the bundled 13-target Config.
func DefaultConfig() *Config {
	return &Config{targets: DefaultTargets(), explicitProject: map[string]bool{}}
}

// Target returns the configuration for name (case-insensitive).
func (c *Config) Target(name string) (TargetConfig, bool) {
	tc, ok := c.targets[strings.ToUpper(name)]
	return tc, ok
}

// Targets returns a defensive copy of all configured targets.
func (c *Config) Targets() map[string]TargetConfig {
	return maps.Clone(c.targets)
}

// TargetNames returns all configured target names in sorted order.
func (c *Config) TargetNames() []string {
	return slices.Sorted(maps.Keys(c.targets))
}

// ResolveTargets validates and normalizes target names into an uppercase filter map.
func (c *Config) ResolveTargets(raw []string) (map[string]bool, error) {
	targets := make(map[string]bool, len(raw))
	var unknown []string
	for _, t := range raw {
		upper := strings.ToUpper(t)
		if _, ok := c.Target(upper); !ok {
			if !slices.Contains(unknown, upper) {
				unknown = append(unknown, upper)
			}
			continue
		}
		targets[upper] = true
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown target(s): %s. Known: %s", strings.Join(unknown, ", "), strings.Join(c.TargetNames(), ", "))
	}
	return targets, nil
}

// IsExplicitProject reports whether target's project_path was explicitly configured.
func (c *Config) IsExplicitProject(name string) bool {
	return c.explicitProject[strings.ToUpper(name)]
}

func (c *Config) resolveTargetMap(filter map[string]bool) ([]string, error) {
	if filter == nil {
		return c.TargetNames(), nil
	}
	var enabled []string
	for raw, ok := range filter {
		if ok {
			enabled = append(enabled, raw)
		}
	}
	resolved, err := c.ResolveTargets(enabled)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(resolved)), nil
}

func (c *Config) knownSet() map[string]bool {
	known := make(map[string]bool, len(c.targets))
	for k := range c.targets {
		known[k] = true
	}
	return known
}

// UserConfigPath returns the XDG-compliant user config file location.
func UserConfigPath() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = "~/.config"
	}
	expanded, err := fsutil.ExpandUser(base)
	if err != nil {
		return "", err
	}
	return filepath.Join(expanded, "supagents", "config.yaml"), nil
}

// LoadConfig returns DefaultTargets overlaid with user YAML config if present.
// Explicit missing paths and broken/non-regular default config paths fail closed.
func LoadConfig(path string) (*Config, error) {
	explicit := path != ""
	var resolved string
	var err error
	if explicit {
		resolved, err = fsutil.ExpandUser(path)
		if err != nil {
			return nil, &ConfigError{Message: "config path cannot be expanded", Err: err}
		}
	} else {
		resolved, err = UserConfigPath()
		if err != nil {
			return nil, &ConfigError{Message: "config path cannot be expanded", Err: err}
		}
	}

	_, lerr := os.Lstat(resolved)
	existsOrLink := lerr == nil
	if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return nil, &ConfigError{Message: "cannot access config path " + resolved, Err: lerr}
	}
	info, serr := os.Stat(resolved)
	isFile := serr == nil && info.Mode().IsRegular()
	if serr != nil && !errors.Is(serr, os.ErrNotExist) {
		return nil, &ConfigError{Message: "cannot access config path " + resolved, Err: serr}
	}
	if explicit && !existsOrLink {
		return nil, &ConfigError{Message: "config file does not exist: " + resolved}
	}
	if existsOrLink && !isFile {
		return nil, &ConfigError{Message: "config path is not a regular file: " + resolved}
	}
	if !isFile {
		return DefaultConfig(), nil
	}

	content, err := fsutil.ReadRegularUTF8(resolved, true)
	if err != nil {
		return nil, &ConfigError{Message: "invalid YAML in " + resolved, Err: err}
	}
	return parseConfigYAML(resolved, content)
}

func parseConfigYAML(resolved, content string) (*Config, error) {
	root, err := frontmatter.ParseMapping(content)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "must be a YAML mapping") {
			return nil, &ConfigError{Message: "config must be a YAML mapping: " + resolved}
		}
		return nil, &ConfigError{Message: "invalid YAML in " + resolved, Err: err}
	}
	if len(root.Content) == 0 {
		return DefaultConfig(), nil
	}
	return mergeConfigNode(root)
}

func mergeConfigNode(root *yaml.Node) (*Config, error) {
	merged := DefaultTargets()
	explicitProject := make(map[string]bool)
	var targetsNode *yaml.Node

	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i]
		v := root.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || k.Value != "targets" {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: unknown top-level key(s): %q", k.Value)}
		}
		targetsNode = v
	}
	if targetsNode == nil || (targetsNode.Kind == yaml.ScalarNode && targetsNode.Tag == "!!null") {
		return NewConfig(merged, explicitProject)
	}
	if targetsNode.Kind != yaml.MappingNode {
		return nil, &ConfigError{Message: "targets must be a mapping"}
	}

	seen := make(map[string]bool)
	for i := 0; i+1 < len(targetsNode.Content); i += 2 {
		nameNode := targetsNode.Content[i]
		valNode := targetsNode.Content[i+1]
		if nameNode.Kind != yaml.ScalarNode || nameNode.Tag != "!!str" || valNode.Kind != yaml.MappingNode {
			return nil, &ConfigError{Message: "targets require string names and mapping values"}
		}
		if err := validateTargetName(nameNode.Value); err != nil {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: %v", err)}
		}
		key := strings.ToUpper(nameNode.Value)
		if seen[key] {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: duplicate target name %q", key)}
		}
		seen[key] = true

		tc, hasProject, err := applyTargetFields(merged[key], valNode)
		if err != nil {
			return nil, &ConfigError{Message: fmt.Sprintf("invalid config: %v", err)}
		}
		if hasProject {
			explicitProject[key] = true
		}
		merged[key] = tc
	}
	return NewConfig(merged, explicitProject)
}

func applyTargetFields(base TargetConfig, node *yaml.Node) (TargetConfig, bool, error) {
	tc := base
	hasProject := false
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i]
		v := node.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			return tc, false, fmt.Errorf("unknown target field(s): %q", k.Value)
		}
		if v.Kind != yaml.ScalarNode || v.Tag != "!!str" {
			return tc, false, fmt.Errorf("%q must be a string", k.Value)
		}
		isProject, err := setTargetField(&tc, k.Value, v.Value)
		if err != nil {
			return tc, false, err
		}
		if isProject {
			hasProject = true
		}
	}
	if tc.GlobalPath == "" || tc.ProjectPath == "" {
		return tc, false, errors.New("target requires both global_path and project_path")
	}
	return tc, hasProject, nil
}

func setTargetField(tc *TargetConfig, key, val string) (bool, error) {
	switch key {
	case "global_path":
		if err := validateTargetPath(val, "global_path"); err != nil {
			return false, err
		}
		tc.GlobalPath = val
		return false, nil
	case "project_path":
		if err := validateTargetPath(val, "project_path"); err != nil {
			return false, err
		}
		tc.ProjectPath = val
		return true, nil
	case "filename_suffix":
		if err := validateFilenameSuffix(val); err != nil {
			return false, err
		}
		tc.FilenameSuffix = val
		return false, nil
	case "format":
		format := OutputFormat(val)
		if err := validateFormat(format); err != nil {
			return false, err
		}
		tc.Format = format
		return false, nil
	case "body_key":
		if err := validateBodyKey(val); err != nil {
			return false, err
		}
		tc.BodyKey = val
		return false, nil
	default:
		return false, fmt.Errorf("unknown target field(s): %q", key)
	}
}

func hasUppercaseForm(s string) bool {
	for _, r := range s {
		if unicode.ToUpper(r) != r || unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

// DetectScope returns ScopeProject if .agents/supagents exists or its parent is
// invalid (failing closed); otherwise it returns ScopeGlobal.
func DetectScope(cwd string) Scope {
	proj := filepath.Join(cwd, ProjectSourcePath)
	parent := filepath.Dir(proj)
	linfo, err := os.Lstat(parent)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return ScopeProject
		}
		return ScopeGlobal
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		statInfo, statErr := os.Stat(parent)
		if statErr != nil || !statInfo.IsDir() {
			return ScopeProject
		}
	} else if !linfo.IsDir() {
		return ScopeProject
	}
	if _, err := os.Lstat(proj); err == nil || !errors.Is(err, os.ErrNotExist) {
		return ScopeProject
	}
	return ScopeGlobal
}

// ScopeRootDir returns the root directory owning outputs for scope.
func ScopeRootDir(scope Scope, cwd string) (string, error) {
	if err := validateScope(scope); err != nil {
		return "", err
	}
	if scope == ScopeProject {
		return cwd, nil
	}
	return os.UserHomeDir()
}

// SourceRoot returns the default source directory for scope.
func SourceRoot(scope Scope, cwd string) (string, error) {
	if err := validateScope(scope); err != nil {
		return "", err
	}
	if scope == ScopeProject {
		return filepath.Join(cwd, ProjectSourcePath), nil
	}
	return fsutil.ExpandUser(GlobalSourcePath)
}

// OutputDir resolves the default output directory for target under scope.
func OutputDir(target TargetConfig, scope Scope, cwd string) (string, error) {
	if err := validateScope(scope); err != nil {
		return "", err
	}
	if scope == ScopeProject {
		expanded, err := fsutil.ExpandUser(target.ProjectPath)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(expanded) {
			return expanded, nil
		}
		return filepath.Join(cwd, expanded), nil
	}
	return fsutil.ExpandUser(target.GlobalPath)
}
