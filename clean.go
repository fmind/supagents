package supagents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fmind/supagents/v7/internal/fsutil"
	"github.com/fmind/supagents/v7/internal/render"
	"github.com/fmind/supagents/v7/internal/sources"
)

// CleanPlan holds orphaned outputs and any blockers preventing cleanup.
type CleanPlan struct {
	Report
	Orphans     []string
	orphanRoots map[string]string
}

// OK reports whether cleanup can proceed without fatal errors, source errors, or source warnings.
func (p CleanPlan) OK() bool {
	return p.Report.OK(true)
}

// Diff computes a root-pinned, ownership-verified deletion diff for an orphaned path.
func (p CleanPlan) Diff(path string) (string, error) {
	root := p.orphanRoots[path]
	if root == "" {
		return "", fmt.Errorf("no confinement root recorded for %s", path)
	}
	return render.OutputDiffInScope(root, path, "", checkOwnedContent)
}

// Unlink re-verifies the ownership marker on path and removes it through the
// os.OpenRoot handle pinned to the confinement root recorded by [Workspace.PlanClean].
func (p CleanPlan) Unlink(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root := p.orphanRoots[path]
	if root == "" {
		return &PathError{Path: path, Message: "no confinement root recorded", Err: os.ErrInvalid}
	}
	if err := fsutil.RemoveCheckedRegularInScope(root, path, checkOwnedContent); err != nil {
		return &PathError{Path: path, Message: err.Error(), Err: err}
	}
	return nil
}

// Clean removes every orphan in p in order, stopping on the first error.
func (p CleanPlan) Clean(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !p.OK() {
		return nil, errors.New("cannot clean while blockers exist")
	}
	removed := make([]string, 0, len(p.Orphans))
	for _, path := range p.Orphans {
		if err := p.Unlink(ctx, path); err != nil {
			return removed, err
		}
		removed = append(removed, path)
	}
	return removed, nil
}

// PlanClean gathers orphaned marker-bearing files alongside any blocking diagnostics.
// Pre-report failures (config, scope, cwd, unknown targets, unreadable source directory,
// or context cancellation) return a non-nil error.
func (w Workspace) PlanClean(ctx context.Context) (CleanPlan, error) {
	resolved, err := resolveOpts(ctx, w, true, false)
	if err != nil {
		return CleanPlan{}, err
	}
	pw, err := planWorkspace(ctx, resolved, true)
	if err != nil {
		return CleanPlan{}, err
	}
	pw.report.FatalErrors = append(pw.report.FatalErrors, checkPlanCollisions(pw.report.Plans, pw.inputs, nil)...)
	plan := CleanPlan{Report: pw.report}
	if !plan.OK() {
		return plan, nil
	}
	orphans, orphanRoots, scanErr, ctxErr := scanOrphans(ctx, pw.rawSources, pw.partialPaths, pw.planned, resolved)
	if ctxErr != nil {
		return CleanPlan{}, ctxErr
	}
	if scanErr != nil {
		plan.FatalErrors = append(plan.FatalErrors, scanErr)
		return plan, nil
	}
	plan.Orphans = orphans
	plan.orphanRoots = orphanRoots
	return plan, nil
}

func planAllExpectedPaths(rawSources []*sources.Source, partialPaths []string, planned []plannedPath, opts resolvedOptions) *pathIndex {
	expected := newPathIndex(len(planned) + len(rawSources) + len(partialPaths))
	for _, p := range planned {
		if res, err := fsutil.ResolvePath(p.outputPath); err == nil {
			expected.add(res)
		}
	}
	for _, src := range rawSources {
		if res, err := fsutil.ResolvePath(src.Path); err == nil {
			expected.add(res)
		}
		if opts.targets == nil {
			continue
		}
		// Protect active outputs emitted by sibling targets sharing a scanned directory.
		// Skip unresolvable directives because they cannot correspond to a valid emitted file.
		for tname, block := range src.Targets {
			if opts.targets[tname] {
				continue
			}
			tc, ok := opts.config.Target(tname)
			if !ok {
				continue
			}
			outPath, err := resolveOutputPath(src, tc, tname, opts, block)
			if err != nil {
				continue
			}
			if res, rerr := fsutil.ResolvePath(outPath); rerr == nil {
				expected.add(res)
			}
		}
	}
	for _, p := range partialPaths {
		if res, err := fsutil.ResolvePath(p); err == nil {
			expected.add(res)
		}
	}
	return expected
}

func targetScopePath(tc TargetConfig, scope Scope) string {
	if scope == ScopeGlobal {
		return tc.GlobalPath
	}
	return tc.ProjectPath
}

func scanOrphans(ctx context.Context, rawSources []*sources.Source, partialPaths []string, planned []plannedPath, opts resolvedOptions) ([]string, map[string]string, *PathError, error) {
	expected := planAllExpectedPaths(rawSources, partialPaths, planned, opts)
	scopeDir, err := scopeRootDir(opts.scope, opts.cwd, opts.homeDir)
	if err != nil {
		return nil, nil, &PathError{Path: opts.cwd, Message: err.Error(), Err: err}, nil
	}
	orphans := make(map[string]string)
	orphanRoots := make(map[string]string)
	for _, tname := range opts.config.TargetNames() {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		if opts.targets != nil && !opts.targets[tname] {
			continue
		}
		tc, _ := opts.config.Target(tname)
		// Skip custom targets that are intentionally scoped only to the other scope when not explicitly filtered.
		if opts.targets == nil && targetScopePath(tc, opts.scope) == "" {
			continue
		}
		outDir, err := outputDir(tc, tname, opts.scope, opts.cwd, opts.homeDir)
		if err != nil {
			return nil, nil, &PathError{Path: targetScopePath(tc, opts.scope), Message: err.Error(), Err: err}, nil
		}
		allowSymlinkDir := allowSymlinkTargetDir(opts.scope, tc, outDir, scopeDir)
		if scanErr := scanTargetDir(outDir, tc, scopeDir, expected, orphans, orphanRoots, allowSymlinkDir); scanErr != nil {
			return nil, nil, scanErr, nil
		}
	}
	keys := slices.Sorted(maps.Keys(orphans))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, orphans[k])
	}
	return out, orphanRoots, nil, nil
}

func handleDirOpenErr(outDir string, err error) *PathError {
	err = fsutil.WrapNotDirErr(err)
	if errors.Is(err, os.ErrNotExist) {
		if isLink, _ := fsutil.IsSymlink(outDir); isLink {
			return &PathError{Path: outDir, Message: err.Error(), Err: err}
		}
		return nil
	}
	return &PathError{Path: outDir, Message: err.Error(), Err: err}
}

func openTargetScope(confinementRoot, outDir string) (*fsutil.ScopeRoot, []os.DirEntry, *PathError) {
	scopeRoot, err := fsutil.OpenScope(confinementRoot)
	if err != nil {
		return nil, nil, handleDirOpenErr(outDir, err)
	}
	entries, err := scopeRoot.ReadDir(outDir)
	if err != nil {
		_ = scopeRoot.Close()
		return nil, nil, handleDirOpenErr(outDir, err)
	}
	return scopeRoot, entries, nil
}

func scanTargetDir(
	outDir string,
	target TargetConfig,
	scopeDir string,
	expected *pathIndex,
	orphans map[string]string,
	orphanRoots map[string]string,
	allowSymlinkDir bool,
) *PathError {
	if perr := checkTargetDirScope(outDir, scopeDir, allowSymlinkDir); perr != nil {
		return perr
	}
	confinementRoot, err := targetConfinementRoot(scopeDir, outDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error(), Err: err}
	}
	scopeRoot, entries, perr := openTargetScope(confinementRoot, outDir)
	if perr != nil || scopeRoot == nil {
		return perr
	}
	defer func() { _ = scopeRoot.Close() }()
	resolvedDir, err := fsutil.ResolvePath(outDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error(), Err: err}
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, target.FilenameSuffix) {
			continue
		}
		resolved := filepath.Join(resolvedDir, name)
		candidate := filepath.Join(outDir, name)
		if expected.matchesExisting(resolved, candidate) {
			continue
		}
		if _, seen := orphans[resolved]; seen {
			continue
		}
		content, readErr := scopeRoot.ReadRegularUTF8(candidate)
		if readErr != nil {
			if errors.Is(readErr, fsutil.ErrNonRegular) ||
				errors.Is(readErr, fsutil.ErrSymlink) ||
				errors.Is(readErr, os.ErrNotExist) ||
				errors.Is(readErr, fsutil.ErrInvalidUTF8) ||
				errors.Is(readErr, fsutil.ErrFileTooLarge) {
				continue
			}
			return &PathError{Path: candidate, Message: readErr.Error(), Err: readErr}
		}
		if render.HasMarker(content) {
			orphans[resolved] = candidate
			orphanRoots[candidate] = confinementRoot
		}
	}
	return nil
}
