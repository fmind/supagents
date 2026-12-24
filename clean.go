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
		return CleanPlan{FatalErrors: []PathError{{Path: "", Message: err.Error()}}}
	}
	rawSources, partialPaths, planned, fatal := collectAndPlanPaths(resolved, true)
	pubSources := toPublicSources(rawSources)
	if len(fatal) > 0 {
		return CleanPlan{Sources: pubSources, FatalErrors: fatal}
	}
	plan := CleanPlan{Sources: pubSources}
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
func UnlinkOrphan(path string) error {
	return fsutil.RemoveCheckedRegular(path, checkOwnedContent)
}

func collectExpectedPaths(rawSources []*sources.Source, partialPaths []string, planned []plannedPath) map[string]bool {
	expected := make(map[string]bool, len(planned)+len(rawSources)+len(partialPaths))
	for _, p := range planned {
		if res, err := fsutil.ResolvePath(p.outputPath); err == nil {
			expected[res] = true
		}
	}
	for _, src := range rawSources {
		if res, err := fsutil.ResolvePath(src.Path); err == nil {
			expected[res] = true
		}
	}
	for _, p := range partialPaths {
		if res, err := fsutil.ResolvePath(p); err == nil {
			expected[res] = true
		}
	}
	return expected
}

func scanOrphans(rawSources []*sources.Source, partialPaths []string, planned []plannedPath, opts Options) ([]string, map[string]string, *PathError) {
	expected := collectExpectedPaths(rawSources, partialPaths, planned)
	scopeDir, err := ScopeRootDir(opts.Scope, opts.CWD)
	if err != nil {
		return nil, nil, &PathError{Path: opts.CWD, Message: err.Error()}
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
			return nil, nil, &PathError{Path: rawDir, Message: err.Error()}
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

func scanTargetDir(
	outDir string,
	target TargetConfig,
	scopeDir string,
	expected map[string]bool,
	orphans map[string]string,
	orphanRoots map[string]string,
	allowSymlinkDir bool,
) *PathError {
	if perr := checkTargetDirScope(outDir, scopeDir, allowSymlinkDir); perr != nil {
		return perr
	}
	confinementRoot, err := targetConfinementRoot(scopeDir, outDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error()}
	}
	entries, err := fsutil.ReadDirInScope(confinementRoot, outDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if isLink, _ := fsutil.IsSymlink(outDir); isLink {
				return &PathError{Path: outDir, Message: err.Error()}
			}
			return nil
		}
		return &PathError{Path: outDir, Message: err.Error()}
	}
	resolvedDir, err := fsutil.ResolvePath(outDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error()}
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, target.FilenameSuffix) {
			continue
		}
		resolved := filepath.Join(resolvedDir, name)
		if expected[resolved] {
			continue
		}
		if _, seen := orphans[resolved]; seen {
			continue
		}
		candidate := filepath.Join(outDir, name)
		content, readErr := fsutil.ReadRegularUTF8InScope(confinementRoot, candidate, false)
		if readErr != nil {
			if errors.Is(readErr, fsutil.ErrNonRegular) ||
				errors.Is(readErr, fsutil.ErrSymlink) ||
				errors.Is(readErr, os.ErrNotExist) ||
				errors.Is(readErr, fsutil.ErrInvalidUTF8) ||
				errors.Is(readErr, fsutil.ErrFileTooLarge) {
				continue
			}
			return &PathError{Path: candidate, Message: readErr.Error()}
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
		return &PathError{Path: outDir, Message: err.Error()}
	}
	if escaped {
		return &PathError{Path: outDir, Message: "output directory resolves outside " + scopeDir}
	}
	if allowSymlinkDir {
		return nil
	}
	link, err := fsutil.FindSymlinkUnder(outDir, scopeDir)
	if err != nil {
		return &PathError{Path: outDir, Message: err.Error()}
	}
	if link != "" {
		return &PathError{Path: link, Message: "refusing symlinked output directory: " + link}
	}
	return nil
}
