package supagents

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v3/internal/frontmatter"
	"github.com/fmind/supagents/v3/internal/fsutil"
	"github.com/fmind/supagents/v3/internal/render"
	"github.com/fmind/supagents/v3/internal/sources"
)

// PathError pairs a failing path with a diagnostic message.
type PathError = sources.PathError

// Source re-exports the parsed source model for inspection in tests and callers.
type Source = sources.Source

// Plan describes one (source x target) file to emit.
type Plan struct {
	Source     *Source
	TargetName string
	Target     TargetConfig
	OutputPath string
	Rendered   string
}

// BuildSummary aggregates sources, plans, writes, orphans, and errors from Build or Check.
type BuildSummary struct {
	Sources           []*Source
	Plans             []Plan
	Written           []string
	SkippedUnchanged  []string
	Orphans           []string
	FatalErrors       []PathError
	OrphanScanSkipped bool
}

// ErrorCount returns the total number of per-source errors.
func (s BuildSummary) ErrorCount() int {
	n := 0
	for _, src := range s.Sources {
		n += len(src.Errors)
	}
	return n
}

// WarningCount returns the total number of per-source warnings.
func (s BuildSummary) WarningCount() int {
	n := 0
	for _, src := range s.Sources {
		n += len(src.Warnings)
	}
	return n
}

// ListResult holds planned source-to-output mappings and any diagnostics.
type ListResult struct {
	Sources     []*Source
	Plans       []Plan
	FatalErrors []PathError
}

// Options configures shared scope, config, target filtering, and source directory behavior.
type Options struct {
	Scope             Scope
	Config            *Config
	CWD               string
	Targets           map[string]bool
	SourceDir         string
	AllowCustomOutput bool
	DryRun            bool
	Strict            bool
}

var sensitiveOutputParts = map[string]bool{
	".cargo": true,
	".git":   true,
	".ssh":   true,
	".venv":  true,
}

func normalizeTargetFilter(filter map[string]bool) map[string]bool {
	if filter == nil {
		return nil
	}
	norm := make(map[string]bool, len(filter))
	for k, enabled := range filter {
		if enabled {
			norm[strings.ToUpper(k)] = true
		}
	}
	return norm
}

func resolveOpts(opts Options) (Options, error) {
	if opts.Config == nil {
		cfg, err := LoadConfig("")
		if err != nil {
			return opts, err
		}
		opts.Config = cfg
	}
	if opts.CWD == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return opts, err
		}
		opts.CWD = cwd
	}
	if opts.Scope == "" {
		opts.Scope = DetectScope(opts.CWD)
	}
	opts.Targets = normalizeTargetFilter(opts.Targets)
	return opts, nil
}

func resolveOutputPath(src *Source, target TargetConfig, scope Scope, cwd string, block *sources.TargetBlock) (string, error) {
	if block.HasOutput {
		p, err := fsutil.ExpandUser(block.Output)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(src.Path), p)
		}
		return p, nil
	}
	dir, err := OutputDir(target, scope, cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, src.Name+target.FilenameSuffix), nil
}

func checkOutputDirective(
	outPath string,
	target TargetConfig,
	tname string,
	cfg *Config,
	scopeDir string,
	scope Scope,
	cwd string,
	directive string,
	allowCustomOutput bool,
) string {
	if !strings.HasSuffix(filepath.Base(outPath), target.FilenameSuffix) {
		return fmt.Sprintf("target %q OUTPUT %q must end with %q", tname, directive, target.FilenameSuffix)
	}
	resolvedOut, err := fsutil.ResolvePath(outPath)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	resolvedScope, err := fsutil.ResolvePath(scopeDir)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	rel, err := filepath.Rel(resolvedScope, resolvedOut)
	if err == nil {
		for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
			if sensitiveOutputParts[strings.ToLower(part)] {
				return fmt.Sprintf("target %q OUTPUT %q targets protected directory (%s)", tname, directive, outPath)
			}
		}
	}
	if allowCustomOutput {
		return ""
	}
	targetDir, err := OutputDir(target, scope, cwd)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	escaped, err := fsutil.EscapesScope(targetDir, scopeDir, false)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	if escaped {
		return fmt.Sprintf("target %q output path resolves outside %s (%s)", tname, scopeDir, targetDir)
	}
	if scope == ScopeProject && !cfg.IsExplicitProject(tname) {
		link, err := fsutil.FindSymlinkUnder(targetDir, scopeDir)
		if err != nil {
			return fmt.Sprintf("%s: invalid output path: %v", tname, err)
		}
		if link != "" {
			return fmt.Sprintf("target %q refuses symlinked output directory: %s", tname, link)
		}
	}
	resolvedTargetDir, err := fsutil.ResolvePath(targetDir)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	if !fsutil.IsWithin(resolvedOut, resolvedTargetDir) {
		return fmt.Sprintf("target %q OUTPUT %q must stay inside %s (pass --allow-custom-output to override)", tname, directive, targetDir)
	}
	return ""
}

func checkOutputPath(
	outPath string,
	target TargetConfig,
	tname string,
	cfg *Config,
	scope Scope,
	cwd string,
	block *sources.TargetBlock,
	allowCustomOutput bool,
) string {
	scopeDir, err := ScopeRootDir(scope, cwd)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	escaped, err := fsutil.EscapesScope(outPath, scopeDir, block.HasOutput)
	if err != nil {
		return fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	if escaped {
		if block.HasOutput {
			return fmt.Sprintf("target %q OUTPUT %q resolves outside %s (%s)", tname, block.Output, scopeDir, outPath)
		}
		return fmt.Sprintf("target %q output path resolves outside %s (%s)", tname, scopeDir, outPath)
	}
	if scope == ScopeProject && (block.HasOutput || !cfg.IsExplicitProject(tname)) {
		link, err := fsutil.FindSymlinkUnder(filepath.Dir(outPath), scopeDir)
		if err != nil {
			return fmt.Sprintf("%s: invalid output path: %v", tname, err)
		}
		if link != "" {
			return fmt.Sprintf("target %q refuses symlinked output directory: %s", tname, link)
		}
	}
	if block.HasOutput {
		return checkOutputDirective(outPath, target, tname, cfg, scopeDir, scope, cwd, block.Output, allowCustomOutput)
	}
	return ""
}

func appendUnique(items []string, msg string) []string {
	if slices.Contains(items, msg) {
		return items
	}
	return append(items, msg)
}

func planSource(src *Source, cfg *Config, scope Scope, cwd string, filter map[string]bool, allowCustomOutput bool) []Plan {
	names := slices.Sorted(maps.Keys(src.Targets))

	var plans []Plan
	for _, tname := range names {
		if filter != nil && !filter[tname] {
			continue
		}
		block := src.Targets[tname]
		target, ok := cfg.Target(tname)
		if !ok {
			continue
		}
		outPath, err := resolveOutputPath(src, target, scope, cwd, block)
		if err != nil {
			src.Errors = appendUnique(src.Errors, fmt.Sprintf("%s: invalid output path: %v", tname, err))
			continue
		}
		if problem := checkOutputPath(outPath, target, tname, cfg, scope, cwd, block, allowCustomOutput); problem != "" {
			src.Errors = appendUnique(src.Errors, problem)
			continue
		}
		if slices.Contains(strings.Split(filepath.ToSlash(outPath), "/"), "..") {
			if resolvedDir, rerr := fsutil.ResolvePath(filepath.Dir(outPath)); rerr == nil {
				outPath = filepath.Join(resolvedDir, filepath.Base(outPath))
			}
		}
		fm := frontmatter.MergeMappings(src.SharedFrontmatter, block.Frontmatter)
		body := frontmatter.ComputeBody(src.Body, block.AppendBody)
		if tname == "CODEX" && (!isNonEmptyStringNode(frontmatter.MapGet(fm, "name")) || !isNonEmptyStringNode(frontmatter.MapGet(fm, "description"))) {
			src.Errors = appendUnique(src.Errors, "CODEX requires non-empty name and description strings")
			continue
		}
		rendered, err := render.Output(src.RelPath, fm, body, string(target.Format), target.BodyKey)
		if err != nil {
			src.Errors = appendUnique(src.Errors, fmt.Sprintf("%s: %v", tname, err))
			continue
		}
		plans = append(plans, Plan{
			Source:     src,
			TargetName: tname,
			Target:     target,
			OutputPath: outPath,
			Rendered:   rendered,
		})
	}
	return plans
}

func isNonEmptyStringNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == "!!str" && strings.TrimSpace(n.Value) != ""
}

func collectAndPlan(opts Options, requireExists bool) ([]*Source, []string, []Plan, []PathError) {
	explicit := opts.SourceDir != ""
	var srcRoot string
	var err error
	if explicit {
		srcRoot, err = fsutil.ExpandUser(opts.SourceDir)
		if err != nil {
			return nil, nil, nil, []PathError{{Path: opts.SourceDir, Message: err.Error()}}
		}
	} else {
		srcRoot, err = SourceRoot(opts.Scope, opts.CWD)
		if err != nil {
			return nil, nil, nil, []PathError{{Path: opts.CWD, Message: err.Error()}}
		}
	}
	scopeDir, err := ScopeRootDir(opts.Scope, opts.CWD)
	if err != nil {
		return nil, nil, nil, []PathError{{Path: opts.CWD, Message: err.Error()}}
	}
	collected, partialPaths, fatalErrors := sources.Collect(scopeDir, srcRoot, explicit, opts.Config.knownSet(), requireExists)
	var plans []Plan
	for _, src := range collected {
		plans = append(plans, planSource(src, opts.Config, opts.Scope, opts.CWD, opts.Targets, opts.AllowCustomOutput)...)
	}
	return collected, partialPaths, plans, fatalErrors
}

func inspectExistingOutput(path string, existing map[string]string) string {
	content, err := fsutil.ReadRegularUTF8(path, false)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return ""
		case errors.Is(err, fsutil.ErrSymlink):
			return "refusing to replace a symlink"
		case errors.Is(err, fsutil.ErrNonRegular):
			return "existing output is not a regular file"
		case errors.Is(err, fsutil.ErrInvalidUTF8):
			return "existing output is not a readable UTF-8 file"
		default:
			return fmt.Sprintf("cannot inspect existing output: %v", err)
		}
	}
	if !render.HasMarker(content) {
		return "refusing to overwrite a file not generated by supagents"
	}
	existing[path] = content
	return ""
}

func validatePlans(summary *BuildSummary, inputs map[string]bool) map[string]string {
	outputs := make(map[string]bool, len(summary.Plans))
	existing := make(map[string]string, len(summary.Plans))
	for _, plan := range summary.Plans {
		resolved, err := fsutil.ResolvePath(plan.OutputPath)
		if err != nil {
			summary.FatalErrors = append(summary.FatalErrors, PathError{Path: plan.OutputPath, Message: err.Error()})
			continue
		}
		var problem string
		switch {
		case inputs[resolved]:
			problem = "output would overwrite a source"
		case outputs[resolved]:
			problem = "multiple outputs resolve to the same path"
		default:
			problem = inspectExistingOutput(plan.OutputPath, existing)
		}
		outputs[resolved] = true
		if problem != "" {
			summary.FatalErrors = append(summary.FatalErrors, PathError{Path: plan.OutputPath, Message: problem})
		}
	}
	return existing
}

func runBuild(opts Options, requireExists bool) (BuildSummary, []string) {
	var summary BuildSummary
	var partialPaths []string
	summary.Sources, partialPaths, summary.Plans, summary.FatalErrors = collectAndPlan(opts, requireExists)
	inputs := make(map[string]bool, len(summary.Sources)+len(partialPaths))
	for _, src := range summary.Sources {
		if r, err := fsutil.ResolvePath(src.Path); err == nil {
			inputs[r] = true
		}
	}
	if len(summary.FatalErrors) == 0 {
		for _, p := range partialPaths {
			if r, err := fsutil.ResolvePath(p); err == nil {
				inputs[r] = true
			}
		}
	}
	existing := validatePlans(&summary, inputs)
	if len(summary.FatalErrors) > 0 || summary.ErrorCount() > 0 || (opts.Strict && summary.WarningCount() > 0) {
		return summary, partialPaths
	}
	scopeDir, err := ScopeRootDir(opts.Scope, opts.CWD)
	if err != nil {
		summary.FatalErrors = append(summary.FatalErrors, PathError{Path: opts.CWD, Message: err.Error()})
		return summary, partialPaths
	}
	checkOwned := func(content string) error {
		if !render.HasMarker(content) {
			return errors.New("refusing to overwrite a file not generated by supagents")
		}
		return nil
	}
	for _, plan := range summary.Plans {
		if prev, ok := existing[plan.OutputPath]; ok && prev == plan.Rendered {
			summary.SkippedUnchanged = append(summary.SkippedUnchanged, plan.OutputPath)
			continue
		}
		if opts.DryRun {
			summary.Written = append(summary.Written, plan.OutputPath)
			continue
		}
		if _, err := fsutil.AtomicWriteInScope(scopeDir, plan.OutputPath, plan.Rendered, false, checkOwned); err != nil {
			summary.FatalErrors = append(summary.FatalErrors, PathError{Path: plan.OutputPath, Message: fmt.Sprintf("write failed: %v", err)})
			break
		}
		summary.Written = append(summary.Written, plan.OutputPath)
	}
	return summary, partialPaths
}

// Build validates and compiles all sources for the requested scope and targets.
func Build(opts Options) BuildSummary {
	resolved, err := resolveOpts(opts)
	if err != nil {
		return BuildSummary{FatalErrors: []PathError{{Path: "", Message: err.Error()}}}
	}
	summary, _ := runBuild(resolved, false)
	return summary
}

// Check verifies outputs and scans configured target directories for orphans without writing.
func Check(opts Options) BuildSummary {
	resolved, err := resolveOpts(opts)
	if err != nil {
		return BuildSummary{FatalErrors: []PathError{{Path: "", Message: err.Error()}}}
	}
	resolved.DryRun = true
	resolved.Strict = false
	summary, partialPaths := runBuild(resolved, true)
	if len(summary.FatalErrors) > 0 || summary.ErrorCount() > 0 || summary.WarningCount() > 0 {
		summary.OrphanScanSkipped = true
		return summary
	}
	orphans, scanErr := scanOrphans(summary.Sources, partialPaths, resolved)
	if scanErr != nil {
		summary.OrphanScanSkipped = true
		summary.FatalErrors = append(summary.FatalErrors, *scanErr)
		return summary
	}
	summary.Orphans = orphans
	return summary
}

// List collects and plans all outputs without inspecting or modifying destination files.
func List(opts Options) ListResult {
	resolved, err := resolveOpts(opts)
	if err != nil {
		return ListResult{FatalErrors: []PathError{{Path: "", Message: err.Error()}}}
	}
	collected, _, plans, fatal := collectAndPlan(resolved, false)
	return ListResult{Sources: collected, Plans: plans, FatalErrors: fatal}
}
