package supagents

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fmind/supagents/v4/internal/fsutil"
	"github.com/fmind/supagents/v4/internal/render"
	"github.com/fmind/supagents/v4/internal/sources"
)

// CleanPlan holds orphaned outputs and any blockers preventing cleanup.
type CleanPlan struct {
	Orphans     []string
	Sources     []*Source
	FatalErrors []PathError
	orphanRoots map[string]string
}

// HasBlockers reports whether any fatal error, source error, or source warning blocks cleanup.
func (p CleanPlan) HasBlockers() bool {
	if len(p.FatalErrors) > 0 {
		return true
	}
	for _, src := range p.Sources {
		if len(src.Errors) > 0 || len(src.Warnings) > 0 {
			return true
		}
	}
	return false
}

// Unlink re-verifies the ownership marker on path and removes it through the
// os.OpenRoot handle pinned to the confinement root recorded by PlanClean.
func (p CleanPlan) Unlink(path string) error {
	root := p.orphanRoots[path]
	if root == "" {
		return fmt.Errorf("no confinement root recorded for %s", path)
	}
	return fsutil.RemoveCheckedRegularInScope(root, path, checkOwnedContent)
}

// PlanClean gathers orphaned marker-bearing files alongside any blocking diagnostics.
func PlanClean(opts Options) CleanPlan {
	resolved, err := resolveOpts(opts)
	if err != nil {
		return CleanPlan{FatalErrors: []PathError{{Path: "", Message: err.Error(), Err: err}}}
	}
	rawSources, partialPaths, planned, fatal := collectAndPlanPaths(resolved, true)
	pubSources := toPublicSources(rawSources)
	plans := renderPlans(planned, pubSources)
	inputs := buildInputIndex(pubSources, partialPaths, len(fatal) == 0)
	fatal = append(fatal, checkPlanCollisions(plans, inputs, nil)...)
	plan := CleanPlan{Sources: pubSources, FatalErrors: fatal}
	if plan.HasBlockers() {
		return plan
	}
	orphans, orphanRoots, scanErr := scanOrphans(rawSources, partialPaths, planned, resolved)
	if scanErr != nil {
		plan.FatalErrors = []PathError{*scanErr}
		return plan
	}
	plan.Orphans = orphans
	plan.orphanRoots = orphanRoots
	return plan
}

// UnlinkOrphan re-verifies the ownership marker on path and removes it through
// the same os.OpenRoot directory handle.
//
// Deprecated: Use [CleanPlan.Unlink] instead.
func UnlinkOrphan(path string) error {
	return fsutil.RemoveCheckedRegular(path, checkOwnedContent)
}

func planAllExpectedPaths(rawSources []*sources.Source, partialPaths []string, planned []plannedPath, opts Options) *pathIndex {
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
		if opts.Targets == nil {
			continue
		}
		// Protect active outputs emitted by sibling targets sharing a scanned directory.
		// Skip unresolvable directives because they cannot correspond to a valid emitted file.
		for tname, block := range src.Targets {
			if opts.Targets[tname] {
				continue
			}
			tc, ok := opts.Config.Target(tname)
			if !ok {
				continue
			}
			outPath, err := resolveOutputPath(src, tc, opts.Scope, opts.CWD, block)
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

func scanOrphans(rawSources []*sources.Source, partialPaths []string, planned []plannedPath, opts Options) ([]string, map[string]string, *PathError) {
	expected := planAllExpectedPaths(rawSources, partialPaths, planned, opts)
	scopeDir, err := ScopeRootDir(opts.Scope, opts.CWD)
	if err != nil {
		return nil, nil, &PathError{Path: opts.CWD, Message: err.Error(), Err: err}
	}
	orphans := make(map[string]string)
	orphanRoots := make(map[string]string)
	for _, tname := range opts.Config.TargetNames() {
		if opts.Targets != nil && !opts.Targets[tname] {
			continue
		}
		tc, _ := opts.Config.Target(tname)
		outDir, err := OutputDir(tc, opts.Scope, opts.CWD)
		if err != nil {
			rawDir := tc.ProjectPath
			if opts.Scope == ScopeGlobal {
				rawDir = tc.GlobalPath
			}
			return nil, nil, &PathError{Path: rawDir, Message: err.Error(), Err: err}
		}
		allowSymlinkDir := opts.Scope != ScopeProject || opts.Config.IsExplicitProject(tname)
		if scanErr := scanTargetDir(outDir, tc, scopeDir, expected, orphans, orphanRoots, allowSymlinkDir); scanErr != nil {
			return nil, nil, scanErr
		}
	}
	keys := slices.Sorted(maps.Keys(orphans))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, orphans[k])
	}
	return out, orphanRoots, nil
}

func handleDirOpenErr(outDir string, err error) *PathError {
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

func checkTargetDirScope(outDir, scopeDir string, allowSymlinkDir bool) *PathError {
	escaped, err := fsutil.EscapesScope(outDir, scopeDir, false)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error(), Err: err}
	}
	if escaped {
		return &PathError{Path: outDir, Message: "output directory resolves outside " + scopeDir}
	}
	if allowSymlinkDir {
		return nil
	}
	link, err := fsutil.FindSymlinkUnder(outDir, scopeDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error(), Err: err}
	}
	if link != "" {
		return &PathError{Path: link, Message: "refusing symlinked output directory: " + link, Err: fsutil.ErrSymlink}
	}
	return nil
}
