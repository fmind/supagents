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

	"github.com/fmind/supagents/v3/internal/frontmatter"
	"github.com/fmind/supagents/v3/internal/fsutil"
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

func validateTargetPath(value, fieldName string) error {
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%s must be a non-empty path without NUL characters", fieldName)
	}
	if fsutil.HasControlChars(value) {
		return fmt.Errorf("%s must not contain control characters", fieldName)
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
	if !strings.HasPrefix(tc.FilenameSuffix, ".") ||
		tc.FilenameSuffix == "." ||
		tc.FilenameSuffix == ".." ||
		strings.ContainsAny(tc.FilenameSuffix, `/\*?[]`+"\x00") ||
		fsutil.HasControlChars(tc.FilenameSuffix) {
		return errors.New("filename_suffix must be an extension without separators, globs, or control characters")
	}
	if tc.Format == "" {
		tc.Format = FormatMarkdown
	}
	if tc.Format != FormatMarkdown && tc.Format != FormatTOML {
		return errors.New("format must be one of [markdown toml]")
	}
	if tc.BodyKey == "" {
		tc.BodyKey = defaultBodyKey
	}
	if strings.TrimSpace(tc.BodyKey) == "" || fsutil.HasControlChars(tc.BodyKey) {
		return errors.New("body_key must be a non-empty string without control characters")
	}
	return nil
}

// DefaultTargets returns a fresh copy of the 13 bundled target definitions.
func DefaultTargets() map[string]TargetConfig {
	return map[string]TargetConfig{
		"AGY": {
			GlobalPath:     "~/.gemini/config/agents",
			ProjectPath:    ".agents/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"CLAUDE": {
			GlobalPath:     "~/.claude/agents",
			ProjectPath:    ".claude/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"CODEX": {
			GlobalPath:     "~/.codex/agents",
			ProjectPath:    ".codex/agents",
			FilenameSuffix: ".toml",
			Format:         FormatTOML,
			BodyKey:        defaultBodyKey,
		},
		"COPILOT": {
			GlobalPath:     "~/.copilot/agents",
			ProjectPath:    ".github/agents",
			FilenameSuffix: ".agent.md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"CURSOR": {
			GlobalPath:     "~/.cursor/agents",
			ProjectPath:    ".cursor/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"FACTORY": {
			GlobalPath:     "~/.factory/droids",
			ProjectPath:    ".factory/droids",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"GEMINI": {
			GlobalPath:     "~/.gemini/agents",
			ProjectPath:    ".gemini/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"GROK": {
			GlobalPath:     "~/.grok/agents",
			ProjectPath:    ".grok/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"KILO": {
			GlobalPath:     "~/.config/kilo/agents",
			ProjectPath:    ".kilo/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"KIRO": {
			GlobalPath:     "~/.kiro/agents",
			ProjectPath:    ".kiro/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"OPENCODE": {
			GlobalPath:     "~/.config/opencode/agents",
			ProjectPath:    ".opencode/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"PI": {
			GlobalPath:     "~/.pi/agent/agents",
			ProjectPath:    ".pi/agents",
			FilenameSuffix: ".md",
			Format:         FormatMarkdown,
			BodyKey:        defaultBodyKey,
		},
		"VIBE": {
			GlobalPath:     "~/.vibe/agents",
			ProjectPath:    ".vibe/agents",
			FilenameSuffix: ".toml",
			Format:         FormatTOML,
			BodyKey:        "instructions",
		},
	}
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
		if !hasUppercaseForm(k) {
			return nil, &ConfigError{Message: "invalid config: target names must contain a letter with an uppercase form"}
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

// IsExplicitProject reports whether target's project_path was explicitly configured.
func (c *Config) IsExplicitProject(name string) bool {
	return c.explicitProject[strings.ToUpper(name)]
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
		if !hasUppercaseForm(nameNode.Value) {
			return nil, &ConfigError{Message: "invalid config: target names must contain a letter with an uppercase form"}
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
		if val == "" {
			return false, errors.New("filename_suffix must be a non-empty extension")
		}
		tc.FilenameSuffix = val
		return false, nil
	case "format":
		if val == "" {
			return false, errors.New("format must be one of [markdown toml]")
		}
		tc.Format = OutputFormat(val)
		return false, nil
	case "body_key":
		if strings.TrimSpace(val) == "" || fsutil.HasControlChars(val) {
			return false, errors.New("body_key must be a non-empty string without control characters")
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
	if scope == ScopeProject {
		return cwd, nil
	}
	return os.UserHomeDir()
}

// SourceRoot returns the default source directory for scope.
func SourceRoot(scope Scope, cwd string) (string, error) {
	if scope == ScopeProject {
		return filepath.Join(cwd, ProjectSourcePath), nil
	}
	return fsutil.ExpandUser(GlobalSourcePath)
}

// OutputDir resolves the default output directory for target under scope.
func OutputDir(target TargetConfig, scope Scope, cwd string) (string, error) {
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
