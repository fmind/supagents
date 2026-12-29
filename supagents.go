package supagents

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/fmind/supagents/v5/internal/fsutil"
	"github.com/fmind/supagents/v5/internal/render"
	"github.com/fmind/supagents/v5/internal/sources"
)

// PathError pairs a failing path with a diagnostic message.
type PathError = sources.PathError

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

// Options configures read-only and cleanup planning operations (Check, List, PlanClean).
// Empty or nil Targets operates on all configured targets.
type Options struct {
	Scope             Scope
	Config            *Config
	CWD               string
	Targets           []string
	SourceDir         string
	AllowCustomOutput bool
}

// BuildOptions configures Build.
// Empty or nil Targets operates on all configured targets.
type BuildOptions struct {
	Scope             Scope
	Config            *Config
	CWD               string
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
}

// ErrorCount returns the total number of per-source errors.
func (r BuildResult) ErrorCount() int {
	return countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r BuildResult) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// DiffOutput computes a root-pinned, ownership-verified unified diff for a planned path.
func (r BuildResult) DiffOutput(path, content string) (string, error) {
	return diffOutputInScope(r.Plans, nil, path, content)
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
	orphanRoots       map[string]string
}

// ErrorCount returns the total number of per-source errors.
func (r CheckResult) ErrorCount() int {
	return countSourceErrors(r.Sources)
}

// WarningCount returns the total number of per-source warnings.
func (r CheckResult) WarningCount() int {
	return countSourceWarnings(r.Sources)
}

// DiffOutput computes a root-pinned, ownership-verified unified diff for a planned or obsolete path.
func (r CheckResult) DiffOutput(path, content string) (string, error) {
	return diffOutputInScope(r.Plans, r.orphanRoots, path, content)
}

// ListResult holds planned source-to-output mappings and any diagnostics.
type ListResult struct {
	Sources     []*Source
	Plans       []Plan
	FatalErrors []PathError
}

// Build validates and compiles all sources for the requested scope and targets.
// Precondition failures (config, scope, cwd, or unknown targets) return a non-nil error.
func Build(opts BuildOptions) (BuildResult, error) {
	resolved, err := resolveOpts(Options{
		Scope:             opts.Scope,
		Config:            opts.Config,
		CWD:               opts.CWD,
		Targets:           opts.Targets,
		SourceDir:         opts.SourceDir,
		AllowCustomOutput: opts.AllowCustomOutput,
	}, opts.DryRun, opts.Strict)
	if err != nil {
		return BuildResult{}, err
	}
	return runBuild(resolved, false).result, nil
}

// Check verifies outputs and scans configured target directories for obsolete files without writing.
// Precondition failures (config, scope, cwd, or unknown targets) return a non-nil error.
func Check(opts Options) (CheckResult, error) {
	resolved, err := resolveOpts(opts, true, false)
	if err != nil {
		return CheckResult{}, err
	}
	run := runBuild(resolved, true)
	res := CheckResult{
		Sources:     run.result.Sources,
		Plans:       run.result.Plans,
		Changed:     run.result.Written,
		Unchanged:   run.result.Unchanged,
		FatalErrors: run.result.FatalErrors,
	}
	if len(res.FatalErrors) > 0 || res.ErrorCount() > 0 || res.WarningCount() > 0 {
		res.OrphanScanSkipped = true
		return res, nil
	}
	orphans, orphanRoots, scanErr := scanOrphans(run.rawSources, run.partialPaths, run.planned, resolved)
	if scanErr != nil {
		res.OrphanScanSkipped = true
		res.FatalErrors = append(res.FatalErrors, *scanErr)
		return res, nil //nolint:nilerr // per-path scan diagnostics belong in FatalErrors, not precondition error
	}
	res.Obsolete = orphans
	res.orphanRoots = orphanRoots
	return res, nil
}

// List collects and plans all outputs without inspecting or modifying destination files.
// Precondition failures (config, scope, cwd, or unknown targets) return a non-nil error.
func List(opts Options) (ListResult, error) {
	resolved, err := resolveOpts(opts, true, false)
	if err != nil {
		return ListResult{}, err
	}
	rawSources, _, planned, fatal := collectAndPlanPaths(resolved, false)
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

func diffOutputInScope(plans []Plan, orphanRoots map[string]string, path, content string) (string, error) {
	root := orphanRoots[path]
	if root == "" {
		for _, p := range plans {
			if p.OutputPath == path {
				root = p.confinementRoot
				break
			}
		}
	}
	if root == "" {
		return "", fmt.Errorf("no confinement root recorded for %s", path)
	}
	return render.OutputDiffInScope(root, path, content, checkOwnedContent)
}

type ownedError struct{}

func (ownedError) Error() string {
	return "refusing to overwrite a file not generated by supagents"
}

func (ownedError) Unwrap() error { return os.ErrExist }

func checkOwnedContent(content string) error {
	if !render.HasMarker(content) {
		return ownedError{}
	}
	return nil
}

type resolvedOptions struct {
	scope             Scope
	config            *Config
	cwd               string
	targets           map[string]bool // nil = all targets
	sourceDir         string
	allowCustomOutput bool
	dryRun            bool
	strict            bool
}

func resolveOpts(opts Options, dryRun, strict bool) (resolvedOptions, error) {
	out := resolvedOptions{
		scope:             opts.Scope,
		config:            opts.Config,
		cwd:               opts.CWD,
		sourceDir:         opts.SourceDir,
		allowCustomOutput: opts.AllowCustomOutput,
		dryRun:            dryRun,
		strict:            strict,
	}
	if out.config == nil {
		cfg, err := LoadConfig("")
		if err != nil {
			return out, err
		}
		out.config = cfg
	}
	if out.cwd == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return out, err
		}
		out.cwd = cwd
	}
	if out.scope == "" {
		out.scope = DetectScope(out.cwd)
	} else if err := validateScope(out.scope); err != nil {
		return out, err
	}
	if len(opts.Targets) > 0 {
		targets, err := out.config.resolveTargets(opts.Targets)
		if err != nil {
			return out, err
		}
		out.targets = targets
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

func runBuild(opts resolvedOptions, requireExists bool) buildRun {
	var res BuildResult
	rawSources, partialPaths, planned, fatal := collectAndPlanPaths(opts, requireExists)
	res.Sources, res.Plans = compilePlans(rawSources, planned)
	res.FatalErrors = fatal
	inputs := buildInputIndex(res.Sources, partialPaths, len(res.FatalErrors) == 0)
	existing := validatePlans(&res, inputs)
	if len(res.FatalErrors) > 0 || res.ErrorCount() > 0 || (opts.strict && res.WarningCount() > 0) {
		return buildRun{result: res, rawSources: rawSources, partialPaths: partialPaths, planned: planned}
	}
	for _, plan := range res.Plans {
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
	return buildRun{result: res, rawSources: rawSources, partialPaths: partialPaths, planned: planned}
}
