package supagents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/fmind/supagents/v6/internal/fsutil"
	"github.com/fmind/supagents/v6/internal/render"
	"github.com/fmind/supagents/v6/internal/sources"
)

// PathError pairs a failing filesystem path with a diagnostic message and optional cause.
type PathError struct {
	Path    string
	Message string
	Err     error
}

// Error formats the diagnostic with its path prefix when available.
func (e PathError) Error() string {
	if e.Path != "" {
		return e.Path + ": " + e.Message
	}
	return e.Message
}

// Unwrap returns the underlying error associated with this PathError.
func (e PathError) Unwrap() error { return e.Err }

func toPublicPathErrors(raw []sources.PathError) []PathError {
	if len(raw) == 0 {
		return nil
	}
	out := make([]PathError, len(raw))
	for i, pe := range raw {
		out[i] = PathError{Path: pe.Path, Message: pe.Message, Err: pe.Err}
	}
	return out
}

func convertCollectErr(err error) error {
	if pe, ok := errors.AsType[sources.PathError](err); ok {
		return PathError{Path: pe.Path, Message: pe.Message, Err: pe.Err}
	}
	return err
}

// Source is a read-only summary of a parsed concrete subagent source.
type Source struct {
	Path     string
	Name     string
	RelPath  string
	Body     string
	Targets  []string
	Warnings []string
	Errors   []string
}

func toPublicSource(s *sources.Source) *Source {
	return &Source{
		Path:     s.Path,
		Name:     s.Name,
		RelPath:  s.RelPath,
		Body:     s.Body,
		Targets:  slices.Sorted(maps.Keys(s.Targets)),
		Warnings: slices.Clone(s.Warnings),
		Errors:   slices.Clone(s.Errors),
	}
}

func toPublicSources(raw []*sources.Source) []*Source {
	if len(raw) == 0 {
		return nil
	}
	out := make([]*Source, len(raw))
	for i, s := range raw {
		out[i] = toPublicSource(s)
	}
	return out
}

// Plan describes one (source x target) file to emit.
type Plan struct {
	Source          *Source
	TargetName      string
	Target          TargetConfig
	OutputPath      string
	Rendered        string
	confinementRoot string
}

type diffEntry struct {
	root     string
	rendered string
}

// Options configures read-only and cleanup planning operations (Check, List, PlanClean).
// Empty or nil Targets operates on all configured targets.
// Relative SourceDir values resolve against CWD and require an explicit Scope.
type Options struct {
	Scope             Scope
	Config            *Config
	CWD               string
	HomeDir           string
	Targets           []string
	SourceDir         string
	AllowCustomOutput bool
}

// BuildOptions configures Build.
// Empty or nil Targets operates on all configured targets.
// Relative SourceDir values resolve against CWD and require an explicit Scope.
type BuildOptions struct {
	Scope             Scope
	Config            *Config
	CWD               string
	HomeDir           string
	Targets           []string
	SourceDir         string
	AllowCustomOutput bool
	DryRun            bool
	Strict            bool
}

// BuildResult aggregates sources, plans, writes, unchanged outputs, and diagnostics from Build.
type BuildResult struct {
	Sources     []*Source
	Plans       []Plan
	Written     []string
	Unchanged   []string
	FatalErrors []PathError
	diffEntries map[string]diffEntry
}

// ErrorCount returns the total number of fatal and per-source errors.
func (r BuildResult) ErrorCount() int {
	return len(r.FatalErrors) + countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r BuildResult) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// OK reports whether the build completed without errors (or warnings when strict is true).
func (r BuildResult) OK(strict bool) bool {
	return r.ErrorCount() == 0 && (!strict || r.WarningCount() == 0)
}

// Diff computes a root-pinned, ownership-verified unified diff for a planned output path.
func (r BuildResult) Diff(path string) (string, error) {
	return diffFromEntries(r.diffEntries, path)
}

// CheckResult aggregates sources, plans, drift, obsolete outputs, and diagnostics from Check.
type CheckResult struct {
	Sources           []*Source
	Plans             []Plan
	Changed           []string
	Unchanged         []string
	Obsolete          []string
	FatalErrors       []PathError
	OrphanScanSkipped bool
	diffEntries       map[string]diffEntry
}

// ErrorCount returns the total number of fatal and per-source errors.
func (r CheckResult) ErrorCount() int {
	return len(r.FatalErrors) + countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r CheckResult) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// OK reports whether all outputs match with zero errors, drift, obsolete files, or strict warnings.
func (r CheckResult) OK(strict bool) bool {
	return r.ErrorCount() == 0 && (!strict || r.WarningCount() == 0) && len(r.Changed) == 0 && len(r.Obsolete) == 0
}

// Diff computes a root-pinned, ownership-verified unified diff for a planned or obsolete path.
func (r CheckResult) Diff(path string) (string, error) {
	return diffFromEntries(r.diffEntries, path)
}

// ListResult holds planned source-to-output mappings and any diagnostics.
type ListResult struct {
	Sources     []*Source
	Plans       []Plan
	FatalErrors []PathError
}

// ErrorCount returns the total number of fatal and per-source errors.
func (r ListResult) ErrorCount() int {
	return len(r.FatalErrors) + countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r ListResult) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// OK reports whether listing completed without errors (or warnings when strict is true).
func (r ListResult) OK(strict bool) bool {
	return r.ErrorCount() == 0 && (!strict || r.WarningCount() == 0)
}

// Build validates and compiles all sources for the requested scope and targets.
// Pre-report failures (config, scope, cwd, unknown targets, unreadable source directory,
// or context cancellation) return a non-nil error.
func Build(ctx context.Context, opts BuildOptions) (BuildResult, error) {
	resolved, err := resolveOpts(ctx, Options{
		Scope:             opts.Scope,
		Config:            opts.Config,
		CWD:               opts.CWD,
		HomeDir:           opts.HomeDir,
		Targets:           opts.Targets,
		SourceDir:         opts.SourceDir,
		AllowCustomOutput: opts.AllowCustomOutput,
	}, opts.DryRun, opts.Strict)
	if err != nil {
		return BuildResult{}, err
	}
	run, err := runBuild(ctx, resolved, false)
	if err != nil {
		return BuildResult{}, err
	}
	return run.result, nil
}

// Check verifies outputs and scans configured target directories for obsolete files without writing.
// Pre-report failures return a non-nil error.
func Check(ctx context.Context, opts Options) (CheckResult, error) {
	resolved, err := resolveOpts(ctx, opts, true, false)
	if err != nil {
		return CheckResult{}, err
	}
	run, err := runBuild(ctx, resolved, true)
	if err != nil {
		return CheckResult{}, err
	}
	res := CheckResult{
		Sources:     run.result.Sources,
		Plans:       run.result.Plans,
		Changed:     run.result.Written,
		Unchanged:   run.result.Unchanged,
		FatalErrors: run.result.FatalErrors,
		diffEntries: run.result.diffEntries,
	}
	if res.ErrorCount() > 0 || res.WarningCount() > 0 {
		res.OrphanScanSkipped = true
		return res, nil
	}
	orphans, orphanRoots, scanErr, ctxErr := scanOrphans(ctx, run.rawSources, run.partialPaths, run.planned, resolved)
	if ctxErr != nil {
		return CheckResult{}, ctxErr
	}
	if scanErr != nil {
		res.OrphanScanSkipped = true
		res.FatalErrors = append(res.FatalErrors, *scanErr)
		return res, nil //nolint:nilerr // per-path scan diagnostics belong in FatalErrors, not precondition error
	}
	res.Obsolete = orphans
	if res.diffEntries == nil {
		res.diffEntries = make(map[string]diffEntry, len(orphanRoots))
	}
	for path, root := range orphanRoots {
		res.diffEntries[path] = diffEntry{root: root, rendered: ""}
	}
	return res, nil
}

// List collects and plans all outputs without inspecting or modifying destination files.
// Pre-report failures return a non-nil error.
func List(ctx context.Context, opts Options) (ListResult, error) {
	resolved, err := resolveOpts(ctx, opts, true, false)
	if err != nil {
		return ListResult{}, err
	}
	rawSources, _, planned, fatal, err := collectAndPlanPaths(ctx, resolved, false)
	if err != nil {
		return ListResult{}, err
	}
	pubSources, plans := compilePlans(rawSources, planned)
	return ListResult{Sources: pubSources, Plans: plans, FatalErrors: fatal}, nil
}

func countSourceErrors(srcs []*Source) int {
	n := 0
	for _, src := range srcs {
		n += len(src.Errors)
	}
	return n
}

func countSourceWarnings(srcs []*Source) int {
	n := 0
	for _, src := range srcs {
		n += len(src.Warnings)
	}
	return n
}

func buildDiffEntries(plans []Plan) map[string]diffEntry {
	entries := make(map[string]diffEntry, len(plans))
	for _, p := range plans {
		entries[p.OutputPath] = diffEntry{root: p.confinementRoot, rendered: p.Rendered}
	}
	return entries
}

func diffFromEntries(entries map[string]diffEntry, path string) (string, error) {
	entry, ok := entries[path]
	if !ok || entry.root == "" {
		return "", fmt.Errorf("no confinement root recorded for %s", path)
	}
	return render.OutputDiffInScope(entry.root, path, entry.rendered, checkOwnedContent)
}

func checkOwnedContent(content string) error {
	if !render.HasMarker(content) {
		return ErrUnownedFile
	}
	return nil
}

type resolvedOptions struct {
	scope             Scope
	config            *Config
	cwd               string
	homeDir           string
	targets           map[string]bool // nil = all targets
	sourceDir         string
	allowCustomOutput bool
	dryRun            bool
	strict            bool
}

func resolveSourceDir(sourceDir, cwd, homeDir string) (string, error) {
	if sourceDir == "" {
		return "", nil
	}
	expanded, err := fsutil.ExpandHome(sourceDir, homeDir)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(cwd, expanded)
	}
	return expanded, nil
}

func resolveOpts(ctx context.Context, opts Options, dryRun, strict bool) (resolvedOptions, error) {
	if err := ctx.Err(); err != nil {
		return resolvedOptions{}, err
	}
	out := resolvedOptions{
		scope:             opts.Scope,
		config:            opts.Config,
		cwd:               opts.CWD,
		homeDir:           opts.HomeDir,
		allowCustomOutput: opts.AllowCustomOutput,
		dryRun:            dryRun,
		strict:            strict,
	}
	if out.cwd == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return out, err
		}
		out.cwd = cwd
	}
	if opts.SourceDir != "" && out.scope == "" {
		return out, ErrScopeRequired
	}
	if out.scope == "" {
		out.scope = DetectScope(out.cwd)
	} else if err := validateScope(out.scope); err != nil {
		return out, err
	}
	if out.config == nil {
		cfg, err := loadDefaultConfig(out.homeDir)
		if err != nil {
			return out, err
		}
		out.config = cfg
	}
	if opts.SourceDir != "" {
		resolvedSrc, err := resolveSourceDir(opts.SourceDir, out.cwd, out.homeDir)
		if err != nil {
			return out, err
		}
		out.sourceDir = resolvedSrc
	}
	if len(opts.Targets) > 0 {
		selected, err := out.config.resolveTargets(opts.Targets)
		if err != nil {
			return out, err
		}
		out.targets = selected
	}
	return out, nil
}

type buildRun struct {
	result       BuildResult
	rawSources   []*sources.Source
	partialPaths []string
	planned      []plannedPath
}

func ensureDir(dir string) error {
	return os.MkdirAll(dir, 0o777) //nolint:gosec // G301: honor process umask cleanly
}

func runBuild(ctx context.Context, opts resolvedOptions, requireExists bool) (buildRun, error) {
	var res BuildResult
	rawSources, partialPaths, planned, fatal, err := collectAndPlanPaths(ctx, opts, requireExists)
	if err != nil {
		return buildRun{}, err
	}
	res.Sources, res.Plans = compilePlans(rawSources, planned)
	res.FatalErrors = fatal
	res.diffEntries = buildDiffEntries(res.Plans)
	inputs := buildInputIndex(res.Sources, partialPaths, len(res.FatalErrors) == 0)
	existing := validatePlans(&res, inputs)
	if !res.OK(opts.strict) {
		return buildRun{result: res, rawSources: rawSources, partialPaths: partialPaths, planned: planned}, nil
	}
	for _, plan := range res.Plans {
		if err := ctx.Err(); err != nil {
			return buildRun{}, err
		}
		if prev, ok := existing[plan.OutputPath]; ok && prev == plan.Rendered {
			res.Unchanged = append(res.Unchanged, plan.OutputPath)
			continue
		}
		if opts.dryRun {
			res.Written = append(res.Written, plan.OutputPath)
			continue
		}
		if err := ensureDir(plan.confinementRoot); err != nil {
			res.FatalErrors = append(res.FatalErrors, PathError{Path: plan.OutputPath, Message: fmt.Sprintf("write failed: %v", err), Err: err})
			break
		}
		if _, err := fsutil.AtomicWriteInScope(plan.confinementRoot, plan.OutputPath, plan.Rendered, false, checkOwnedContent); err != nil {
			res.FatalErrors = append(res.FatalErrors, PathError{Path: plan.OutputPath, Message: fmt.Sprintf("write failed: %v", err), Err: err})
			break
		}
		res.Written = append(res.Written, plan.OutputPath)
	}
	return buildRun{result: res, rawSources: rawSources, partialPaths: partialPaths, planned: planned}, nil
}
