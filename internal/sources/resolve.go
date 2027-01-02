package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fmind/supagents/v7/internal/frontmatter"
	"github.com/fmind/supagents/v7/internal/fsutil"
)

const (
	stateUnvisited uint8 = iota
	stateVisiting
	stateDone
	stateFailed
)

const (
	maxPartialDepth     = 64
	maxPartialAncestors = 64
)

type partialResolver struct {
	root         string
	knownTargets map[string]bool
	allowedRoot  string
	scopeRoot    *fsutil.ScopeRoot
	fsys         fs.FS
	ancestors    map[string][]*Source
	depth        map[string]int
	partialSet   map[string]bool
	state        map[string]uint8
	fatalErrors  []*PathError
}

func newPartialResolver(root string, knownTargets map[string]bool, allowedRoot string, scopeRoot *fsutil.ScopeRoot) *partialResolver {
	return &partialResolver{
		root:         root,
		knownTargets: knownTargets,
		allowedRoot:  allowedRoot,
		scopeRoot:    scopeRoot,
		ancestors:    make(map[string][]*Source),
		depth:        make(map[string]int),
		partialSet:   make(map[string]bool),
		state:        make(map[string]uint8),
	}
}

func (r *partialResolver) fail(ppath, msg string, err error) {
	r.fatalErrors = append(r.fatalErrors, &PathError{Path: ppath, Message: msg, Err: err})
	r.state[ppath] = stateFailed
}

func (r *partialResolver) loadPartial(ppath string) (cachedRaw, error) {
	if r.fsys != nil {
		return r.loadFromFS(ppath, true)
	}
	isLink, err := fsutil.IsSymlink(ppath)
	if err != nil {
		return cachedRaw{}, err
	}
	if isLink {
		return cachedRaw{}, &frontmatter.ParseError{Message: "refusing symlinked partial: " + filepath.Base(ppath)}
	}
	info, statErr := os.Stat(ppath)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return cachedRaw{}, &frontmatter.ParseError{Message: "extended partial does not exist: " + filepath.Base(ppath)}
		}
		return cachedRaw{}, statErr
	}
	if !info.Mode().IsRegular() {
		return cachedRaw{}, &frontmatter.ParseError{Message: "partial is not a regular file: " + filepath.Base(ppath)}
	}
	return parseSingle(ppath, r.root, r.knownTargets, true, r.allowedRoot, r.scopeRoot)
}

func (r *partialResolver) loadFromFS(name string, partial bool) (cachedRaw, error) {
	if err := validateFilename(name, partial); err != nil {
		return cachedRaw{}, err
	}
	kind := "source"
	if partial {
		kind = "partial"
	}
	linfo, err := fs.Lstat(r.fsys, name)
	if err != nil {
		if partial && errors.Is(err, fs.ErrNotExist) {
			return cachedRaw{}, &frontmatter.ParseError{Message: "extended partial does not exist: " + name}
		}
		return cachedRaw{}, err
	}
	if fsutil.IsReparseOrSymlink(linfo.Mode()) {
		if partial {
			return cachedRaw{}, &frontmatter.ParseError{Message: "refusing symlinked partial: " + name}
		}
		return cachedRaw{}, fmt.Errorf("%w: %s", fsutil.ErrSymlink, name)
	}
	if !linfo.Mode().IsRegular() {
		return cachedRaw{}, &frontmatter.ParseError{Message: fmt.Sprintf("%s is not a regular file: %s", kind, name)}
	}
	if linfo.Size() > fsutil.MaxFileBytes {
		return cachedRaw{}, fmt.Errorf("%w: %s", fsutil.ErrFileTooLarge, name)
	}
	f, err := r.fsys.Open(name)
	if err != nil {
		return cachedRaw{}, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return cachedRaw{}, err
	}
	if !info.Mode().IsRegular() {
		return cachedRaw{}, &frontmatter.ParseError{Message: fmt.Sprintf("%s is not a regular file: %s", kind, name)}
	}
	if info.Size() > fsutil.MaxFileBytes {
		return cachedRaw{}, fmt.Errorf("%w: %s", fsutil.ErrFileTooLarge, name)
	}
	data, err := io.ReadAll(io.LimitReader(f, fsutil.MaxFileBytes+1))
	if err != nil {
		return cachedRaw{}, err
	}
	if int64(len(data)) > fsutil.MaxFileBytes {
		return cachedRaw{}, fmt.Errorf("%w: %s", fsutil.ErrFileTooLarge, name)
	}
	if !utf8.Valid(data) {
		return cachedRaw{}, fmt.Errorf("%w: %s", fsutil.ErrInvalidUTF8, name)
	}
	return parseSingleText(name, name, name, string(data), r.knownTargets, partial)
}

func appendUniqueAncestors(dst []*Source, seen map[string]bool, chain []*Source) []*Source {
	for _, anc := range chain {
		if !seen[anc.Path] {
			seen[anc.Path] = true
			dst = append(dst, anc)
		}
	}
	return dst
}

func (r *partialResolver) recordCycle(ppath string, stack []string) error {
	idx := max(slices.Index(stack, ppath), 0)
	cycle := stack[idx:]
	names := make([]string, 0, len(cycle)+1)
	for _, p := range cycle {
		names = append(names, filepath.Base(p))
	}
	names = append(names, filepath.Base(ppath))
	r.fail(cycle[0], "cyclic partial inheritance: "+strings.Join(names, " -> "), nil)
	for _, p := range cycle {
		r.state[p] = stateFailed
	}
	return &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
}

func (r *partialResolver) joinRef(ref string) string {
	if r.fsys != nil {
		return ref
	}
	return filepath.Join(r.root, ref)
}

func (r *partialResolver) collectParentChain(ppath string, extends, nextStack []string) ([]*Source, int, error) {
	seen := make(map[string]bool)
	var chain []*Source
	maxParentDepth := 0
	for _, ref := range extends {
		parent := r.joinRef(ref)
		parentChain, err := r.resolvePartial(parent, nextStack)
		if err != nil {
			if _, inherited := errors.AsType[*InheritedPartialError](err); inherited {
				r.state[ppath] = stateFailed
				return nil, 0, err
			}
			r.fail(ppath, err.Error(), err)
			return nil, 0, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
		}
		if d := r.depth[parent]; d > maxParentDepth {
			maxParentDepth = d
		}
		if maxParentDepth >= maxPartialDepth {
			msg := fmt.Sprintf("partial inheritance exceeds maximum depth (%d)", maxPartialDepth)
			r.fail(ppath, msg, &frontmatter.ParseError{Message: msg})
			return nil, 0, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
		}
		chain = appendUniqueAncestors(chain, seen, parentChain)
		if len(chain) >= maxPartialAncestors {
			msg := fmt.Sprintf("partial inheritance exceeds maximum ancestor count (%d)", maxPartialAncestors)
			r.fail(ppath, msg, &frontmatter.ParseError{Message: msg})
			return nil, 0, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
		}
	}
	return chain, maxParentDepth, nil
}

func (r *partialResolver) resolvePartial(ppath string, stack []string) ([]*Source, error) {
	switch r.state[ppath] {
	case stateDone:
		return r.ancestors[ppath], nil
	case stateFailed:
		return nil, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
	case stateVisiting:
		return nil, r.recordCycle(ppath, stack)
	}
	if len(stack) >= maxPartialDepth {
		msg := fmt.Sprintf("partial inheritance exceeds maximum depth (%d)", maxPartialDepth)
		r.fail(ppath, msg, &frontmatter.ParseError{Message: msg})
		return nil, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
	}
	raw, err := r.loadPartial(ppath)
	if err != nil {
		if r.partialSet[ppath] {
			r.fail(ppath, err.Error(), err)
			return nil, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
		}
		return nil, err
	}
	r.state[ppath] = stateVisiting
	nextStack := append(slices.Clone(stack), ppath)
	chain, maxParentDepth, err := r.collectParentChain(ppath, raw.extends, nextStack)
	if err != nil {
		return nil, err
	}
	curDepth := maxParentDepth + 1
	if curDepth > maxPartialDepth {
		msg := fmt.Sprintf("partial inheritance exceeds maximum depth (%d)", maxPartialDepth)
		r.fail(ppath, msg, &frontmatter.ParseError{Message: msg})
		return nil, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
	}
	chain = append(chain, raw.src)
	if len(chain) > 1 {
		if err := validateChain(chain); err != nil {
			r.fail(ppath, err.Error(), err)
			return nil, &InheritedPartialError{Message: "inherited partial failed: " + filepath.Base(ppath)}
		}
	}
	r.ancestors[ppath] = chain
	r.depth[ppath] = curDepth
	r.state[ppath] = stateDone
	return chain, nil
}

func (r *partialResolver) validateAll(ctx context.Context, partialPaths []string) error {
	for _, ppath := range partialPaths {
		r.partialSet[ppath] = true
	}
	for _, ppath := range partialPaths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.state[ppath] == stateUnvisited {
			_, _ = r.resolvePartial(ppath, nil)
		}
	}
	return nil
}

func (r *partialResolver) resolveSource(srcPath string) (*Source, error) {
	var (
		raw cachedRaw
		err error
	)
	if r.fsys != nil {
		raw, err = r.loadFromFS(srcPath, false)
	} else {
		raw, err = parseSingle(srcPath, r.root, r.knownTargets, false, r.allowedRoot, r.scopeRoot)
	}
	if err != nil {
		return nil, err
	}
	if len(raw.extends) == 0 {
		return raw.src, nil
	}
	seen := make(map[string]bool)
	var chain []*Source
	for _, ref := range raw.extends {
		parentChain, err := r.resolvePartial(r.joinRef(ref), nil)
		if err != nil {
			return nil, err
		}
		chain = appendUniqueAncestors(chain, seen, parentChain)
		if len(chain) > maxPartialAncestors {
			return nil, &frontmatter.ParseError{Message: fmt.Sprintf("partial inheritance exceeds maximum ancestor count (%d)", maxPartialAncestors)}
		}
	}
	return mergeChain(chain, raw.src)
}

// CollectFS parses every top-level concrete source and _*.md partial in fsys
// without touching the host filesystem.
func CollectFS(fsys fs.FS, knownTargets map[string]bool) ([]*Source, []*PathError, error) {
	if fsys == nil {
		return nil, nil, errors.New("source filesystem must not be nil")
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, nil, err
	}
	var sourcePaths, partialPaths []string
	for _, entry := range entries {
		name := entry.Name()
		if path.Ext(name) != ".md" {
			continue
		}
		if strings.HasPrefix(name, "_") {
			partialPaths = append(partialPaths, name)
		} else {
			sourcePaths = append(sourcePaths, name)
		}
	}
	slices.Sort(sourcePaths)
	slices.Sort(partialPaths)
	resolver := newPartialResolver(".", knownTargets, "", nil)
	resolver.fsys = fsys
	if err := resolver.validateAll(context.Background(), partialPaths); err != nil {
		return nil, nil, err
	}
	var out []*Source
	for _, name := range sourcePaths {
		src, err := resolver.resolveSource(name)
		if err != nil {
			if _, ok := errors.AsType[*InheritedPartialError](err); ok {
				continue
			}
			resolver.fatalErrors = append(resolver.fatalErrors, &PathError{Path: name, Message: err.Error(), Err: err})
			continue
		}
		out = append(out, src)
	}
	return out, resolver.fatalErrors, nil
}

func resolveCollectRoot(scopeDir, srcRoot string, explicitSourceDir, requireExists bool) (root, allowedRoot string, err error) {
	if explicitSourceDir {
		return resolveExplicitCollectRoot(srcRoot)
	}
	return resolveScopedCollectRoot(scopeDir, srcRoot, requireExists)
}

func resolveExplicitCollectRoot(srcRoot string) (root, allowedRoot string, err error) {
	info, statErr := os.Stat(srcRoot)
	if statErr != nil {
		statErr = fsutil.WrapNotDirErr(statErr)
		if errors.Is(statErr, os.ErrNotExist) {
			if parentErr := fsutil.CheckParentDirs(filepath.Dir(srcRoot)); parentErr != nil {
				return "", "", &PathError{Path: srcRoot, Message: parentErr.Error(), Err: parentErr}
			}
			return "", "", &PathError{Path: srcRoot, Message: "source directory does not exist", Err: statErr}
		}
		return "", "", &PathError{Path: srcRoot, Message: statErr.Error(), Err: statErr}
	}
	if !info.IsDir() {
		return "", "", &PathError{Path: srcRoot, Message: "source path is not a directory", Err: fsutil.ErrNonRegular}
	}
	allowed, rerr := fsutil.ResolvePath(srcRoot)
	if rerr != nil {
		return "", "", &PathError{Path: srcRoot, Message: rerr.Error(), Err: rerr}
	}
	return srcRoot, allowed, nil
}

func resolveScopedCollectRoot(scopeDir, srcRoot string, requireExists bool) (root, allowedRoot string, err error) {
	if serr := checkScopedSourceDir(scopeDir, srcRoot, requireExists); serr != nil {
		return "", "", &PathError{Path: srcRoot, Message: serr.Error(), Err: serr}
	}
	allowed, rerr := fsutil.ResolvePath(scopeDir)
	if rerr != nil {
		return "", "", &PathError{Path: srcRoot, Message: rerr.Error(), Err: rerr}
	}
	return srcRoot, allowed, nil
}

func checkScopedSourceDir(scopeDir, srcRoot string, requireExists bool) error {
	escaped, escErr := fsutil.EscapesScope(srcRoot, scopeDir, true)
	if escErr != nil {
		return escErr
	}
	if escaped {
		return errors.New("source directory resolves outside " + scopeDir)
	}
	if err := fsutil.CheckParentDirs(srcRoot); err != nil {
		return err
	}
	info, err := os.Stat(srcRoot)
	if err != nil {
		err = fsutil.WrapNotDirErr(err)
		if !requireExists && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("source directory does not exist: %w", err)
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("source path is not a directory: %w", fsutil.ErrNonRegular)
	}
	return nil
}

// Collect parses every concrete source and _*.md partial in srcRoot.
// Pre-report directory or cancellation errors return a non-nil error; per-file
// parse and partial errors are returned in the PathError slice.
func Collect(ctx context.Context, scopeDir, srcRoot string, explicitSourceDir bool, knownTargets map[string]bool, requireExists bool) ([]*Source, []string, []*PathError, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	root, allowedRoot, rootErr := resolveCollectRoot(scopeDir, srcRoot, explicitSourceDir, requireExists)
	if rootErr != nil {
		return nil, nil, nil, rootErr
	}
	paths, partialPaths, err := listMarkdownFiles(root)
	if err != nil {
		if !explicitSourceDir && errors.Is(err, os.ErrNotExist) {
			if isLink, _ := fsutil.IsSymlink(root); !isLink {
				return nil, nil, nil, nil
			}
		}
		err = fsutil.WrapNotDirErr(err)
		return nil, nil, nil, &PathError{Path: root, Message: err.Error(), Err: err}
	}
	scopeRoot, err := fsutil.OpenScope(allowedRoot)
	if err != nil {
		err = fsutil.WrapNotDirErr(err)
		return nil, nil, nil, &PathError{Path: allowedRoot, Message: err.Error(), Err: err}
	}
	defer func() { _ = scopeRoot.Close() }()
	resolver := newPartialResolver(root, knownTargets, allowedRoot, scopeRoot)
	if err := resolver.validateAll(ctx, partialPaths); err != nil {
		return nil, nil, nil, err
	}
	var out []*Source
	for _, srcPath := range paths {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		src, err := resolver.resolveSource(srcPath)
		if err != nil {
			if _, ok := errors.AsType[*InheritedPartialError](err); ok {
				continue
			}
			resolver.fatalErrors = append(resolver.fatalErrors, &PathError{Path: srcPath, Message: err.Error(), Err: err})
			continue
		}
		out = append(out, src)
	}
	return out, partialPaths, resolver.fatalErrors, nil
}
