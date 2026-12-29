package supagents

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fmind/supagents/v5/internal/frontmatter"
	"github.com/fmind/supagents/v5/internal/fsutil"
)

// InitResult summarizes a created or previewed source file.
type InitResult struct {
	Path    string
	Targets []string
}

// InitOptions configures InitSource.
// Empty or nil Targets scaffolds all configured targets.
type InitOptions struct {
	Stem      string
	Scope     Scope
	Config    *Config
	CWD       string
	Targets   []string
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
func InitSource(opts InitOptions) (InitResult, error) {
	stem, err := ValidateSourceName(opts.Stem)
	if err != nil {
		return InitResult{}, err
	}
	resolved, err := resolveOpts(Options{
		Scope:   opts.Scope,
		Config:  opts.Config,
		CWD:     opts.CWD,
		Targets: opts.Targets,
	}, opts.DryRun, false)
	if err != nil {
		return InitResult{}, err
	}
	var selected []string
	if resolved.targets == nil {
		selected = resolved.config.TargetNames()
	} else {
		selected = slices.Sorted(maps.Keys(resolved.targets))
	}
	effectiveDir, scopeDir, err := resolveInitDir(resolved.scope, resolved.cwd, opts.SourceDir)
	if err != nil {
		return InitResult{}, fmt.Errorf("cannot resolve source directory: %w", err)
	}
	targetPath := filepath.Join(effectiveDir, stem+".md")
	if err := validateInitTarget(targetPath, opts.Force, scopeDir); err != nil {
		return InitResult{}, err
	}

	fm := frontmatter.NewMapping()
	frontmatter.MapSet(fm, frontmatter.StringNode("name"), frontmatter.StringNode(stem))
	frontmatter.MapSet(fm, frontmatter.StringNode("description"), frontmatter.StringNode("TODO — describe when this agent should be invoked."))
	for _, key := range selected {
		frontmatter.MapSet(fm, frontmatter.StringNode(key), targetInitDefaults(key))
	}
	dumped, err := frontmatter.DumpYAML(fm)
	if err != nil {
		return InitResult{}, err
	}
	title := titleCaseStem(stem)
	content := fmt.Sprintf("---\n%s---\n\n# %s\n\nYou are the specialized %s agent. TODO — describe persona and capabilities.\n", dumped, title, stem)
	if !opts.DryRun {
		if err := writeInitFile(scopeDir, targetPath, content, opts.SourceDir != "", opts.Force); err != nil {
			return InitResult{}, fmt.Errorf("could not initialize %s: %w", targetPath, err)
		}
	}
	return InitResult{Path: targetPath, Targets: selected}, nil
}

func writeInitFile(scopeDir, targetPath, content string, ensureScope, force bool) error {
	if ensureScope {
		if err := ensureDir(scopeDir); err != nil {
			return err
		}
	}
	var checkExisting func(string) error
	if !force {
		checkExisting = func(string) error {
			return fmt.Errorf("%s %w. Use --force to overwrite", targetPath, os.ErrExist)
		}
	}
	_, err := fsutil.AtomicWriteInScope(scopeDir, targetPath, content, force, checkExisting)
	return err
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
		return abs, abs, nil
	}
	dir, err := SourceRoot(scope, cwd)
	if err != nil {
		return "", "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	scopeDir, err = scopeRootDir(scope, cwd)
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
	if fsutil.IsReparseOrSymlink(linfo.Mode()) {
		return fmt.Errorf("refusing to replace a symlink (%w): %s", fsutil.ErrSymlink, targetPath)
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("%s exists and is %w", targetPath, fsutil.ErrNonRegular)
	}
	if !force {
		return fmt.Errorf("%s %w. Use --force to overwrite", targetPath, os.ErrExist)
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
