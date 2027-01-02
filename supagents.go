package supagents

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/fmind/supagents/v7/internal/fsutil"
	"github.com/fmind/supagents/v7/internal/render"
	"github.com/fmind/supagents/v7/internal/sources"
)

// PathError pairs a failing filesystem path with a diagnostic message and optional cause.
type PathError struct {
	Path    string
	Message string
	Err     error
}

// Error formats the diagnostic with its path prefix when available.
func (e *PathError) Error() string {
	if e.Path != "" {
		return e.Path + ": " + e.Message
	}
	return e.Message
}

// Unwrap returns the underlying error associated with this PathError.
func (e *PathError) Unwrap() error { return e.Err }

func toPublicPathErrors(raw []*sources.PathError) []*PathError {
	if len(raw) == 0 {
		return nil
	}
	out := make([]*PathError, len(raw))
	for i, pe := range raw {
		out[i] = &PathError{Path: pe.Path, Message: pe.Message, Err: pe.Err}
	}
	return out
}

func convertCollectErr(err error) error {
	if pe, ok := errors.AsType[*sources.PathError](err); ok {
		return &PathError{Path: pe.Path, Message: pe.Message, Err: pe.Err}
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

// Report holds shared sources, plans, and diagnostics across compilation operations.
type Report struct {
	Sources     []*Source
	Plans       []Plan
	FatalErrors []*PathError
}

// ErrorCount returns the total number of fatal and per-source errors.
func (r Report) ErrorCount() int {
	return len(r.FatalErrors) + countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r Report) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// OK reports whether the operation completed without errors (or warnings when strict is true).
func (r Report) OK(strict bool) bool {
	return r.ErrorCount() == 0 && (!strict || r.WarningCount() == 0)
}

// Workspace configures a supagents compilation scope and target set.
// The zero value uses auto-detected scope, the current working directory, and default config.
// Relative SourceDir values resolve against CWD and require an explicit Scope.
type Workspace struct {
	Scope             Scope
	Config            *Config
	CWD               string
	HomeDir           string
	Targets           []string
	SourceDir         string
	AllowCustomOutput bool
}

// BuildOptions configures [Workspace.Build].
type BuildOptions struct {
	DryRun bool
	Strict bool
}

// BuildResult aggregates writes, unchanged outputs, and diagnostics from [Workspace.Build].
type BuildResult struct {
	Report
	Written     []string
	Unchanged   []string
	diffEntries map[string]diffEntry
}

// Diff computes a root-pinned, ownership-verified unified diff for a planned output path.
func (r BuildResult) Diff(path string) (string, error) {
	return diffFromEntries(r.diffEntries, path)
}

// CheckResult aggregates drift, obsolete outputs, and diagnostics from [Workspace.Check].
type CheckResult struct {
	Report
	Changed           []string
	Unchanged         []string
	Obsolete          []string
	OrphanScanSkipped bool
	diffEntries       map[string]diffEntry
}

// OK reports whether all outputs match with zero errors, drift, obsolete files, or strict warnings.
func (r CheckResult) OK(strict bool) bool {
	return r.Report.OK(strict) && len(r.Changed) == 0 && len(r.Obsolete) == 0
}

// Diff computes a root-pinned, ownership-verified unified diff for a planned or obsolete path.
func (r CheckResult) Diff(path string) (string, error) {
	return diffFromEntries(r.diffEntries, path)
}

// Compile parses and renders all top-level sources and _*.md partials in fsys
// without reading or writing the host filesystem.
// A nil cfg uses [DefaultConfig]; empty targets compiles all configured targets.
// In-memory compilation ignores OUTPUT directives and sets [Plan.OutputPath] to
// the bare filename (name + suffix), so same-suffix targets share that value.
func Compile(fsys fs.FS, cfg *Config, targets ...string) (Report, error) {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	var selected map[string]bool
	if len(targets) > 0 {
		var err error
		selected, err = cfg.resolveTargets(targets)
		if err != nil {
			return Report{}, err
		}
	}
	rawSources, fatal, err := sources.CollectFS(fsys, cfg.knownSet())
	if err != nil {
		return Report{}, err
	}
	var planned []plannedPath
	for i, src := range rawSources {
		for _, tname := range slices.Sorted(maps.Keys(src.Targets)) {
			if selected != nil && !selected[tname] {
				continue
			}
			tc, ok := cfg.Target(tname)
			if !ok {
				continue
			}
			planned = append(planned, plannedPath{
				source:     src,
				srcIndex:   i,
				targetName: tname,
				target:     tc,
				block:      src.Targets[tname],
				outputPath: src.Name + tc.FilenameSuffix,
			})
		}
	}
	pubSources, plans := compilePlans(rawSources, planned)
	return Report{
		Sources:     pubSources,
		Plans:       plans,
		FatalErrors: toPublicPathErrors(fatal),
	}, nil
}

// SourceRoot returns the effective source directory for w.
func (w Workspace) SourceRoot() (string, error) {
	cwd := w.CWD
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	if w.SourceDir != "" {
		if w.Scope == "" {
			return "", ErrScopeRequired
		}
		if err := validateScope(w.Scope); err != nil {
			return "", err
		}
		return resolveSourceDir(w.SourceDir, cwd, w.HomeDir)
	}
	scope := w.Scope
	if scope == "" {
		scope = DetectScope(cwd)
	}
	return sourceRoot(scope, cwd, w.HomeDir)
}

// Build validates and compiles all sources for the workspace.
// Pre-report failures (config, scope, cwd, unknown targets, unreadable source directory,
// or context cancellation) return a non-nil error.
func (w Workspace) Build(ctx context.Context, opts BuildOptions) (BuildResult, error) {
	resolved, err := resolveOpts(ctx, w, opts.DryRun, opts.Strict)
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
func (w Workspace) Check(ctx context.Context) (CheckResult, error) {
	resolved, err := resolveOpts(ctx, w, true, false)
	if err != nil {
		return CheckResult{}, err
	}
	run, err := runBuild(ctx, resolved, true)
	if err != nil {
		return CheckResult{}, err
	}
	res := CheckResult{
		Report:      run.result.Report,
		Changed:     run.result.Written,
		Unchanged:   run.result.Unchanged,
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
		res.FatalErrors = append(res.FatalErrors, scanErr)
		return res, nil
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

// List collects, plans, and collision-checks all outputs without inspecting or modifying destination files.
// Pre-report failures return a non-nil error.
func (w Workspace) List(ctx context.Context) (Report, error) {
	resolved, err := resolveOpts(ctx, w, true, false)
	if err != nil {
		return Report{}, err
	}
	pw, err := planWorkspace(ctx, resolved, false)
	if err != nil {
		return Report{}, err
	}
	pw.report.FatalErrors = append(pw.report.FatalErrors, checkPlanCollisions(pw.report.Plans, pw.inputs, nil)...)
	return pw.report, nil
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

func resolveOpts(ctx context.Context, w Workspace, dryRun, strict bool) (resolvedOptions, error) {
	if err := ctx.Err(); err != nil {
		return resolvedOptions{}, err
	}
	out := resolvedOptions{
		scope:             w.Scope,
		config:            w.Config,
		cwd:               w.CWD,
		homeDir:           w.HomeDir,
		allowCustomOutput: w.AllowCustomOutput,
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
	if w.SourceDir != "" && out.scope == "" {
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
	if w.SourceDir != "" {
		resolvedSrc, err := resolveSourceDir(w.SourceDir, out.cwd, out.homeDir)
		if err != nil {
			return out, err
		}
		out.sourceDir = resolvedSrc
	}
	if len(w.Targets) > 0 {
		selected, err := out.config.resolveTargets(w.Targets)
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
	pw, err := planWorkspace(ctx, opts, requireExists)
	if err != nil {
		return buildRun{}, err
	}
	res := BuildResult{
		Report:      pw.report,
		diffEntries: buildDiffEntries(pw.report.Plans),
	}
	existing := validatePlans(&res, pw.inputs)
	if res.ErrorCount() > 0 || (!opts.dryRun && !res.OK(opts.strict)) {
		return buildRun{result: res, rawSources: pw.rawSources, partialPaths: pw.partialPaths, planned: pw.planned}, nil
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
			res.FatalErrors = append(res.FatalErrors, &PathError{Path: plan.OutputPath, Message: fmt.Sprintf("write failed: %v", err), Err: err})
			break
		}
		if _, err := fsutil.AtomicWriteInScope(plan.confinementRoot, plan.OutputPath, plan.Rendered, false, checkOwnedContent); err != nil {
			res.FatalErrors = append(res.FatalErrors, &PathError{Path: plan.OutputPath, Message: fmt.Sprintf("write failed: %v", err), Err: err})
			break
		}
		res.Written = append(res.Written, plan.OutputPath)
	}
	return buildRun{result: res, rawSources: pw.rawSources, partialPaths: pw.partialPaths, planned: pw.planned}, nil
}
