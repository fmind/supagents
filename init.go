package supagents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fmind/supagents/v4/internal/frontmatter"
	"github.com/fmind/supagents/v4/internal/fsutil"
)

// InitResult summarizes a source scaffolding attempt.
type InitResult struct {
	Path    string
	Targets []string
	Err     error
}

// InitOptions configures InitSource.
type InitOptions struct {
	Stem      string
	Scope     Scope
	Config    *Config
	CWD       string
	Targets   map[string]bool
	SourceDir string
	Force     bool
	DryRun    bool
}

// ValidateSourceName strips an optional trailing .md suffix and validates the source stem.
func ValidateSourceName(name string) (string, error) {
	stem := strings.TrimSuffix(name, ".md")
	if !frontmatter.SourceFilenameRe.MatchString(stem + ".md") {
		return "", fmt.Errorf("name %q must match ^[a-z0-9][a-z0-9_-]*$ (lowercase letters, digits, '-_')", name)
	}
	return stem, nil
}

// InitSource validates and scaffolds a new source Markdown file.
func InitSource(opts InitOptions) InitResult {
	stem := opts.Stem
	if !frontmatter.SourceFilenameRe.MatchString(stem + ".md") {
		return InitResult{
			Path: stem + ".md",
			Err:  fmt.Errorf("name %q must match ^[a-z0-9][a-z0-9_-]*$ (lowercase letters, digits, '-_')", stem),
		}
	}
	cfg := opts.Config
	if cfg == nil {
		var err error
		cfg, err = LoadConfig("")
		if err != nil {
			return InitResult{Path: stem + ".md", Err: err}
		}
	}
	selected, err := cfg.resolveTargetMap(opts.Targets)
	if err != nil {
		return InitResult{Path: stem + ".md", Err: err}
	}
	cwd := opts.CWD
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return InitResult{Path: stem + ".md", Targets: selected, Err: err}
		}
	}
	scope := opts.Scope
	if scope == "" {
		scope = DetectScope(cwd)
	} else if err := validateScope(scope); err != nil {
		return InitResult{Path: stem + ".md", Targets: selected, Err: err}
	}
	effectiveDir, scopeDir, err := resolveInitDir(scope, cwd, opts.SourceDir)
	if err != nil {
		return InitResult{Path: stem + ".md", Targets: selected, Err: fmt.Errorf("cannot resolve source directory: %w", err)}
	}
	targetPath := filepath.Join(effectiveDir, stem+".md")
	if err := validateInitTarget(targetPath, opts.Force, scopeDir); err != nil {
		return InitResult{Path: targetPath, Targets: selected, Err: err}
	}

	fm := frontmatter.NewMapping()
	frontmatter.MapSet(fm, frontmatter.StringNode("name"), frontmatter.StringNode(stem))
	frontmatter.MapSet(fm, frontmatter.StringNode("description"), frontmatter.StringNode("TODO — describe when this agent should be invoked."))
	for _, key := range selected {
		frontmatter.MapSet(fm, frontmatter.StringNode(key), targetInitDefaults(key))
	}
	dumped, err := frontmatter.DumpYAML(fm)
	if err != nil {
		return InitResult{Path: targetPath, Targets: selected, Err: err}
	}
	title := titleCaseStem(stem)
	content := fmt.Sprintf("---\n%s---\n\n# %s\n\nYou are the specialized %s agent. TODO — describe persona and capabilities.\n", dumped, title, stem)
	if !opts.DryRun {
		checkExisting := func(string) error {
			if !opts.Force {
				return fmt.Errorf("%s already exists. Use --force to overwrite", targetPath)
			}
			return nil
		}
		if _, err := fsutil.AtomicWriteInScope(scopeDir, targetPath, content, opts.Force, checkExisting); err != nil {
			return InitResult{Path: targetPath, Targets: selected, Err: fmt.Errorf("could not initialize %s: %w", targetPath, err)}
		}
	}
	return InitResult{Path: targetPath, Targets: selected}
}

func resolveInitDir(scope Scope, cwd, sourceDir string) (absDir, scopeDir string, err error) {
	if sourceDir != "" {
		expanded, err := fsutil.ExpandUser(sourceDir)
		if err != nil {
			return "", "", err
		}
		abs, err := filepath.Abs(expanded)
		if err != nil {
			return "", "", err
		}
		return abs, "", nil
	}
	dir, err := SourceRoot(scope, cwd)
	if err != nil {
		return "", "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	scopeDir, err = ScopeRootDir(scope, cwd)
	if err != nil {
		return "", "", err
	}
	return abs, scopeDir, nil
}

func validateInitTarget(targetPath string, force bool, scopeDir string) error {
	parent := filepath.Dir(targetPath)
	if scopeDir != "" {
		escaped, err := fsutil.EscapesScope(parent, scopeDir, true)
		if err != nil {
			return fmt.Errorf("cannot inspect %s: %w", targetPath, err)
		}
		if escaped {
			return fmt.Errorf("source directory resolves outside %s: %s", scopeDir, parent)
		}
	}
	if err := fsutil.CheckParentDirs(parent); err != nil {
		return err
	}
	linfo, err := os.Lstat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("cannot inspect %s: %w", targetPath, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to replace a symlink: %s", targetPath)
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("%s exists and is not a regular file", targetPath)
	}
	if !force {
		return fmt.Errorf("%s already exists. Use --force to overwrite", targetPath)
	}
	return nil
}

func titleCaseStem(stem string) string {
	spaced := strings.NewReplacer("-", " ", "_", " ").Replace(stem)
	words := strings.Fields(spaced)
	for i, w := range words {
		if w == "" {
			continue
		}
		r := []rune(w)
		if r[0] >= 'a' && r[0] <= 'z' {
			r[0] -= 'a' - 'A'
		}
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
