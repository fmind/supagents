package supagents

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v4/internal/frontmatter"
	"github.com/fmind/supagents/v4/internal/fsutil"
	"github.com/fmind/supagents/v4/internal/render"
	"github.com/fmind/supagents/v4/internal/sources"
)

var sensitiveOutputParts = map[string]bool{
	".cargo": true,
	".git":   true,
	".ssh":   true,
	".venv":  true,
}

func hasTrailingSep(p string) bool {
	return strings.HasSuffix(p, "/") || strings.HasSuffix(p, `\`)
}

func splitRawParentBase(p string) (parent, base string) {
	idx := strings.LastIndexByte(p, '/')
	if filepath.Separator == '\\' {
		if bIdx := strings.LastIndexByte(p, '\\'); bIdx > idx {
			idx = bIdx
		}
	}
	if idx < 0 {
		return ".", p
	}
	if idx == 0 {
		return p[:1], p[1:]
	}
	if filepath.Separator == '\\' && idx == 2 && len(p) >= 3 && p[1] == ':' {
		return p[:3], p[3:]
	}
	return p[:idx], p[idx+1:]
}

func resolveOutputPath(src *sources.Source, target TargetConfig, scope Scope, cwd string, block *sources.TargetBlock) (string, error) {
	if !block.HasOutput {
		dir, err := OutputDir(target, scope, cwd)
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, src.Name+target.FilenameSuffix), nil
	}
	if fsutil.IsUNCOrDevicePath(block.Output) {
		return "", fmt.Errorf("OUTPUT %q must not be a UNC or device path", block.Output)
	}
	if hasTrailingSep(block.Output) {
		return "", fmt.Errorf("OUTPUT %q must not end with a path separator", block.Output)
	}
	p, err := fsutil.ExpandUserRaw(block.Output)
	if err != nil {
		return "", err
	}
	p = filepath.FromSlash(p)
	if filepath.IsAbs(p) {
		return p, nil
	}
	srcDir, rerr := fsutil.ResolvePath(filepath.Dir(src.Path))
	if rerr != nil {
		return "", rerr
	}
	if filepath.Separator == '\\' && strings.HasPrefix(p, `\`) {
		return filepath.VolumeName(srcDir) + p, nil
	}
	return fsutil.JoinRaw(srcDir, p), nil
}

func targetConfinementRoot(scopeDir, outDir string) (string, error) {
	resolvedScope, err := fsutil.ResolvePath(scopeDir)
	if err != nil {
		return "", err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return "", err
	}
	absDir, err := filepath.Abs(outDir)
	if err != nil {
		return "", err
	}
	cleanDir := filepath.Clean(absDir)
	if fsutil.IsWithin(cleanDir, resolvedScope) || fsutil.IsWithin(cleanDir, filepath.Clean(absScope)) {
		return scopeDir, nil
	}
	return outDir, nil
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
	_, base := splitRawParentBase(outPath)
	if !strings.HasSuffix(base, target.FilenameSuffix) {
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
	allowSymlinkDir := scope != ScopeProject || cfg.IsExplicitProject(tname)
	if perr := checkTargetDirScope(targetDir, scopeDir, allowSymlinkDir); perr != nil {
		if errors.Is(perr.Err, fsutil.ErrSymlink) {
			return fmt.Sprintf("target %q refuses symlinked output directory: %s", tname, perr.Path)
		}
		if perr.Err != nil {
			return fmt.Sprintf("%s: invalid output path: %v", tname, perr.Err)
		}
		return fmt.Sprintf("target %q output path resolves outside %s (%s)", tname, scopeDir, targetDir)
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
	tname string,
	cfg *Config,
	scope Scope,
	cwd string,
	block *sources.TargetBlock,
) (scopeDir, problem string) {
	scopeDir, err := ScopeRootDir(scope, cwd)
	if err != nil {
		return "", fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	escaped, err := fsutil.EscapesScope(outPath, scopeDir, block.HasOutput)
	if err != nil {
		return "", fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	if escaped {
		if block.HasOutput {
			return "", fmt.Sprintf("target %q OUTPUT %q resolves outside %s (%s)", tname, block.Output, scopeDir, outPath)
		}
		return "", fmt.Sprintf("target %q output path resolves outside %s (%s)", tname, scopeDir, outPath)
	}
	rawParent, _ := splitRawParentBase(outPath)
	if scope == ScopeProject && (block.HasOutput || !cfg.IsExplicitProject(tname)) {
		link, err := fsutil.FindSymlinkUnder(rawParent, scopeDir)
		if err != nil {
			return "", fmt.Sprintf("%s: invalid output path: %v", tname, err)
		}
		if link != "" {
			return "", fmt.Sprintf("target %q refuses symlinked output directory: %s", tname, link)
		}
	}
	return scopeDir, ""
}

func appendUnique(items []string, msg string) []string {
	if slices.Contains(items, msg) {
		return items
	}
	return append(items, msg)
}

type plannedPath struct {
	source          *sources.Source
	srcIndex        int
	targetName      string
	target          TargetConfig
	block           *sources.TargetBlock
	outputPath      string
	confinementRoot string
}

func finalizeOutputPath(
	outPath, scopeDir string,
	target TargetConfig,
	tname string,
	cfg *Config,
	scope Scope,
	cwd string,
	block *sources.TargetBlock,
	allowCustomOutput bool,
) (finalOut, confinementRoot, problem string) {
	if !block.HasOutput {
		croot, err := targetConfinementRoot(scopeDir, filepath.Dir(outPath))
		if err != nil {
			return "", "", fmt.Sprintf("%s: invalid output path: %v", tname, err)
		}
		return outPath, croot, ""
	}
	rawParent, base := splitRawParentBase(outPath)
	resolvedParent, err := fsutil.ResolvePath(rawParent)
	if err != nil {
		return "", "", fmt.Sprintf("%s: invalid output path: %v", tname, err)
	}
	finalOut = filepath.Join(resolvedParent, base)
	if prob := checkOutputDirective(finalOut, target, tname, cfg, scopeDir, scope, cwd, block.Output, allowCustomOutput); prob != "" {
		return "", "", prob
	}
	return finalOut, scopeDir, ""
}

func planSourcePaths(src *sources.Source, srcIndex int, cfg *Config, scope Scope, cwd string, filter map[string]bool, allowCustomOutput bool) []plannedPath {
	names := slices.Sorted(maps.Keys(src.Targets))
	var out []plannedPath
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
		scopeDir, problem := checkOutputPath(outPath, tname, cfg, scope, cwd, block)
		if problem != "" {
			src.Errors = appendUnique(src.Errors, problem)
			continue
		}
		finalOut, confinementRoot, fprob := finalizeOutputPath(outPath, scopeDir, target, tname, cfg, scope, cwd, block, allowCustomOutput)
		if fprob != "" {
			src.Errors = appendUnique(src.Errors, fprob)
			continue
		}
		out = append(out, plannedPath{
			source:          src,
			srcIndex:        srcIndex,
			targetName:      tname,
			target:          target,
			block:           block,
			outputPath:      finalOut,
			confinementRoot: confinementRoot,
		})
	}
	return out
}

func compilePlans(rawSources []*sources.Source, planned []plannedPath) ([]*Source, []Plan) {
	type renderedItem struct {
		pp       plannedPath
		rendered string
	}
	items := make([]renderedItem, 0, len(planned))
	for _, pp := range planned {
		fm := frontmatter.MergeMappings(pp.source.SharedFrontmatter, pp.block.Frontmatter)
		body := frontmatter.ComputeBody(pp.source.Body, pp.block.AppendBody)
		if missing := missingRequiredFields(pp.targetName, fm); len(missing) > 0 {
			msg := fmt.Sprintf("%s requires non-empty %s strings", pp.targetName, strings.Join(missing, " and "))
			pp.source.Errors = appendUnique(pp.source.Errors, msg)
			continue
		}
		rendered, err := render.Output(pp.source.RelPath, fm, body, string(pp.target.Format), pp.target.BodyKey)
		if err != nil {
			pp.source.Errors = appendUnique(pp.source.Errors, fmt.Sprintf("%s: %v", pp.targetName, err))
			continue
		}
		items = append(items, renderedItem{pp: pp, rendered: rendered})
	}
	pubSources := toPublicSources(rawSources)
	plans := make([]Plan, 0, len(items))
	for _, item := range items {
		plans = append(plans, Plan{
			Source:          pubSources[item.pp.srcIndex],
			TargetName:      item.pp.targetName,
			Target:          item.pp.target,
			OutputPath:      item.pp.outputPath,
			Rendered:        item.rendered,
			confinementRoot: item.pp.confinementRoot,
		})
	}
	return pubSources, plans
}

func missingRequiredFields(targetName string, fm *yaml.Node) []string {
	req := targetRequiredFields(targetName)
	var missing []string
	for _, field := range req {
		if !isNonEmptyStringNode(frontmatter.MapGet(fm, field)) {
			missing = append(missing, field)
		}
	}
	return missing
}

func isNonEmptyStringNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == "!!str" && strings.TrimSpace(n.Value) != ""
}

func collectAndPlanPaths(opts Options, requireExists bool) ([]*sources.Source, []string, []plannedPath, []PathError) {
	explicit := opts.SourceDir != ""
	var srcRoot string
	var err error
	if explicit {
		srcRoot, err = fsutil.ExpandUser(opts.SourceDir)
		if err != nil {
			return nil, nil, nil, []PathError{{Path: opts.SourceDir, Message: err.Error(), Err: err}}
		}
	} else {
		srcRoot, err = SourceRoot(opts.Scope, opts.CWD)
		if err != nil {
			return nil, nil, nil, []PathError{{Path: opts.CWD, Message: err.Error(), Err: err}}
		}
	}
	scopeDir, err := ScopeRootDir(opts.Scope, opts.CWD)
	if err != nil {
		return nil, nil, nil, []PathError{{Path: opts.CWD, Message: err.Error(), Err: err}}
	}
	collected, partialPaths, fatalErrors := sources.Collect(scopeDir, srcRoot, explicit, opts.Config.knownSet(), requireExists)
	var planned []plannedPath
	for i, src := range collected {
		planned = append(planned, planSourcePaths(src, i, opts.Config, opts.Scope, opts.CWD, opts.Targets, opts.AllowCustomOutput)...)
	}
	return collected, partialPaths, planned, fatalErrors
}

type pathIndex struct {
	exact  map[string]bool
	folded map[string][]string
}

func newPathIndex(capacity int) *pathIndex {
	return &pathIndex{
		exact:  make(map[string]bool, capacity),
		folded: make(map[string][]string, capacity),
	}
}

func (idx *pathIndex) add(resolved string) {
	if idx.exact[resolved] {
		return
	}
	idx.exact[resolved] = true
	key := strings.ToLower(resolved)
	idx.folded[key] = append(idx.folded[key], resolved)
}

func (idx *pathIndex) hasFolded(resolved string) bool {
	return len(idx.folded[strings.ToLower(resolved)]) > 0
}

func (idx *pathIndex) matchesExisting(resolved, candidate string) bool {
	if idx.exact[resolved] {
		return true
	}
	peers := idx.folded[strings.ToLower(resolved)]
	if len(peers) == 0 {
		return false
	}
	candInfo, err := os.Stat(candidate)
	if err != nil {
		return false
	}
	for _, peer := range peers {
		if peerInfo, perr := os.Stat(peer); perr == nil && os.SameFile(candInfo, peerInfo) {
			return true
		}
	}
	return false
}

func buildInputIndex(pubSources []*Source, partialPaths []string, includePartials bool) *pathIndex {
	capHint := len(pubSources)
	if includePartials {
		capHint += len(partialPaths)
	}
	inputs := newPathIndex(capHint)
	for _, src := range pubSources {
		if r, err := fsutil.ResolvePath(src.Path); err == nil {
			inputs.add(r)
		}
	}
	if includePartials {
		for _, p := range partialPaths {
			if r, err := fsutil.ResolvePath(p); err == nil {
				inputs.add(r)
			}
		}
	}
	return inputs
}

func checkPlanCollisions(plans []Plan, inputs *pathIndex, inspect func(Plan) (string, error)) []PathError {
	outputs := newPathIndex(len(plans))
	isCaseInsensitiveOS := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	var errs []PathError
	for _, plan := range plans {
		resolved, err := fsutil.ResolvePath(plan.OutputPath)
		if err != nil {
			errs = append(errs, PathError{Path: plan.OutputPath, Message: err.Error(), Err: err})
			continue
		}
		var (
			problem string
			cause   error
		)
		switch {
		case inputs.matchesExisting(resolved, plan.OutputPath):
			problem = "output would overwrite a source"
			cause = os.ErrExist
		case outputs.exact[resolved] || (isCaseInsensitiveOS && outputs.hasFolded(resolved)) || outputs.matchesExisting(resolved, plan.OutputPath):
			problem = "multiple outputs resolve to the same path"
			cause = os.ErrExist
		case inspect != nil:
			problem, cause = inspect(plan)
		}
		outputs.add(resolved)
		if problem != "" {
			errs = append(errs, PathError{Path: plan.OutputPath, Message: problem, Err: cause})
		}
	}
	return errs
}

func inspectExistingOutput(confinementRoot, path string, existing map[string]string) (string, error) {
	content, err := fsutil.ReadRegularUTF8InScope(confinementRoot, path)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return "", nil
		case errors.Is(err, fsutil.ErrSymlink):
			return "refusing to replace a symlink", err
		case errors.Is(err, fsutil.ErrNonRegular):
			return "existing output is not a regular file", err
		case errors.Is(err, fsutil.ErrInvalidUTF8):
			return "existing output is not a readable UTF-8 file", err
		default:
			return fmt.Sprintf("cannot inspect existing output: %v", err), err
		}
	}
	if err := checkOwnedContent(content); err != nil {
		return err.Error(), err
	}
	existing[path] = content
	return "", nil
}

func validatePlans(summary *BuildSummary, inputs *pathIndex) map[string]string {
	existing := make(map[string]string, len(summary.Plans))
	errs := checkPlanCollisions(summary.Plans, inputs, func(plan Plan) (string, error) {
		return inspectExistingOutput(plan.confinementRoot, plan.OutputPath, existing)
	})
	summary.FatalErrors = append(summary.FatalErrors, errs...)
	return existing
}
