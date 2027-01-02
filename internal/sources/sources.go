// Package sources parses concrete subagent sources, _*.md partials, and
// deduplicated post-order DAG inheritance.
package sources

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v7/internal/frontmatter"
	"github.com/fmind/supagents/v7/internal/fsutil"
)

// BodySlot is the placeholder substituted with child instructions in partials.
const BodySlot = "{{BODY}}"

var (
	// SourceFilenameRe matches valid concrete source filenames.
	SourceFilenameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*\.md$`)
	// PartialFilenameRe matches valid partial filenames.
	PartialFilenameRe = regexp.MustCompile(`^_[a-z0-9][a-z0-9_-]*\.md$`)
	// Directives lists recognized uppercase target directives.
	Directives = []string{"OUTPUT", "APPEND_BODY"}
)

// InheritedPartialError reports failure caused by an already-reported partial error.
type InheritedPartialError struct {
	Message string
}

func (e *InheritedPartialError) Error() string { return e.Message }

// Unwrap returns a ParseError view so callers checking *frontmatter.ParseError also match.
func (e *InheritedPartialError) Unwrap() error { return &frontmatter.ParseError{Message: e.Message} }

// ParseExtends normalizes and validates an extends partial reference or non-empty list.
func ParseExtends(node *yaml.Node) ([]string, error) {
	if node == nil {
		return nil, &frontmatter.ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
	}
	var rawItems []string
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag != "!!str" {
			return nil, &frontmatter.ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
		}
		rawItems = []string{node.Value}
	case yaml.SequenceNode:
		if len(node.Content) == 0 {
			return nil, &frontmatter.ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
		}
		rawItems = make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
				return nil, &frontmatter.ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
			}
			rawItems = append(rawItems, item.Value)
		}
	default:
		return nil, &frontmatter.ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
	}

	out := make([]string, 0, len(rawItems))
	for _, raw := range rawItems {
		if raw == "" || raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, `/\`) {
			return nil, &frontmatter.ParseError{Message: fmt.Sprintf("invalid partial reference in 'extends': %q", raw)}
		}
		filename := raw
		if !strings.HasSuffix(filename, ".md") {
			filename += ".md"
		}
		if !PartialFilenameRe.MatchString(filename) {
			return nil, &frontmatter.ParseError{Message: fmt.Sprintf("invalid partial reference in 'extends': %q; expected '_name' or '_name.md'", raw)}
		}
		out = append(out, filename)
	}
	return out, nil
}

// PathError pairs a failing filesystem path with a human-readable diagnostic and optional underlying error.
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

// TargetBlock holds one target's parsed frontmatter overrides and directives.
type TargetBlock struct {
	Frontmatter *yaml.Node
	Output      string
	HasOutput   bool
	AppendBody  string
}

// Source represents a parsed concrete subagent source (after resolving extends).
type Source struct {
	Path              string
	Name              string
	RelPath           string
	SharedFrontmatter *yaml.Node
	Body              string
	Targets           map[string]*TargetBlock
	Warnings          []string
	Errors            []string
	DisabledTargets   map[string]bool
}

// listMarkdownFiles partitions concrete source paths and _*.md partial paths
// directly inside root in one directory read, including non-regular entries
// so downstream checks fail closed.
func listMarkdownFiles(root string) (sourcePaths, partialPaths []string, err error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) != ".md" {
			continue
		}
		full := filepath.Join(root, name)
		if strings.HasPrefix(name, "_") {
			partialPaths = append(partialPaths, full)
		} else {
			sourcePaths = append(sourcePaths, full)
		}
	}
	slices.Sort(sourcePaths)
	slices.Sort(partialPaths)
	return sourcePaths, partialPaths, nil
}

func parseTargetBlock(name string, value *yaml.Node, src *Source) *TargetBlock {
	if value == nil || (value.Kind == yaml.ScalarNode && value.Tag == "!!null") {
		return &TargetBlock{Frontmatter: frontmatter.NewMapping()}
	}
	if value.Kind != yaml.MappingNode {
		src.Warnings = append(src.Warnings, fmt.Sprintf("target %q must be a YAML mapping (got %s); skipping", name, nodeKindName(value)))
		return nil
	}
	tb := &TargetBlock{Frontmatter: frontmatter.NewMapping()}
	fmBuilder := frontmatter.NewMapBuilder(tb.Frontmatter)
	for i := 0; i+1 < len(value.Content); i += 2 {
		kNode := value.Content[i]
		vNode := value.Content[i+1]
		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			src.Warnings = append(src.Warnings, fmt.Sprintf("non-string key %q in target %q ignored", kNode.Value, name))
			continue
		}
		key := kNode.Value
		if !frontmatter.IsUpperKey(key) {
			fmBuilder.Set(frontmatter.CloneNode(kNode), frontmatter.CloneNode(vNode))
			continue
		}
		switch key {
		case "OUTPUT":
			if vNode.Kind != yaml.ScalarNode || vNode.Tag != "!!str" || strings.TrimSpace(vNode.Value) == "" ||
				fsutil.HasControlChars(vNode.Value) || fsutil.IsUNCOrDevicePath(vNode.Value) ||
				strings.HasSuffix(vNode.Value, "/") || strings.HasSuffix(vNode.Value, `\`) {
				src.Errors = append(src.Errors, fmt.Sprintf("directive 'OUTPUT' in target %q must be a non-empty file path string without control characters, UNC/device prefix, or trailing separator; skipping this target's emit", name))
				return nil
			}
			tb.Output = vNode.Value
			tb.HasOutput = true
		case "APPEND_BODY":
			if vNode.Kind == yaml.ScalarNode && vNode.Tag == "!!null" {
				tb.AppendBody = ""
			} else if vNode.Kind == yaml.ScalarNode && vNode.Tag == "!!str" {
				tb.AppendBody = vNode.Value
			} else {
				src.Warnings = append(src.Warnings, fmt.Sprintf("directive 'APPEND_BODY' in target %q must be a string; ignored", name))
			}
		default:
			src.Warnings = append(src.Warnings, fmt.Sprintf("unknown directive %q in target %q (known: %s)", key, name, strings.Join(Directives, ", ")))
		}
	}
	return tb
}

func nodeKindName(n *yaml.Node) string {
	switch n.Kind {
	case yaml.SequenceNode:
		return "sequence"
	case yaml.MappingNode:
		return "mapping"
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return "string"
		case "!!bool":
			return "bool"
		case "!!int":
			return "int"
		case "!!float":
			return "float"
		case "!!null":
			return "null"
		default:
			return strings.TrimPrefix(n.Tag, "!!")
		}
	default:
		return "node"
	}
}

func populateSourceFields(src *Source, fm *yaml.Node, knownTargets map[string]bool) {
	sortedKnown := slices.Sorted(maps.Keys(knownTargets))
	sharedBuilder := frontmatter.NewMapBuilder(src.SharedFrontmatter)

	for i := 0; i+1 < len(fm.Content); i += 2 {
		kNode := fm.Content[i]
		vNode := fm.Content[i+1]
		if kNode.Kind != yaml.ScalarNode || kNode.Tag != "!!str" {
			src.Warnings = append(src.Warnings, fmt.Sprintf("non-string top-level key %q ignored", kNode.Value))
			continue
		}
		key := kNode.Value
		if key == "extends" {
			continue
		}
		if !frontmatter.IsUpperKey(key) {
			sharedBuilder.Set(frontmatter.CloneNode(kNode), frontmatter.CloneNode(vNode))
			continue
		}
		if !knownTargets[key] {
			src.Warnings = append(src.Warnings, fmt.Sprintf("unknown top-level key %q (known targets: %s)", key, strings.Join(sortedKnown, ", ")))
			continue
		}
		if vNode.Kind == yaml.ScalarNode && vNode.Tag == "!!bool" && strings.EqualFold(vNode.Value, "false") {
			delete(src.Targets, key)
			src.DisabledTargets[key] = true
			continue
		}
		if block := parseTargetBlock(key, vNode, src); block != nil {
			src.Targets[key] = block
		} else {
			delete(src.Targets, key)
			src.DisabledTargets[key] = true
		}
	}
}

func readSourceFile(path, kind string, partial bool, allowedRoot string, scopeRoot *fsutil.ScopeRoot) (string, error) {
	text, err := readSourceContent(path, kind, partial, allowedRoot, scopeRoot)
	if err != nil {
		if errors.Is(err, fsutil.ErrNonRegular) {
			return "", &frontmatter.ParseError{Message: fmt.Sprintf("%s is not a regular file: %s", kind, filepath.Base(path))}
		}
		if partial && errors.Is(err, fsutil.ErrSymlink) {
			return "", &frontmatter.ParseError{Message: "refusing symlinked partial: " + filepath.Base(path)}
		}
		return "", err
	}
	return text, nil
}

func readSourceContent(path, kind string, partial bool, allowedRoot string, scopeRoot *fsutil.ScopeRoot) (string, error) {
	if allowedRoot == "" || scopeRoot == nil {
		return fsutil.ReadRegularUTF8(path, !partial)
	}
	resolved, rerr := fsutil.ResolvePath(path)
	if rerr != nil {
		return "", rerr
	}
	if !fsutil.IsWithin(resolved, allowedRoot) {
		return "", &frontmatter.ParseError{Message: fmt.Sprintf("%s resolves outside allowed root: %s", kind, filepath.Base(path))}
	}
	if partial {
		resolvedDir, derr := fsutil.ResolvePath(filepath.Dir(path))
		if derr != nil {
			return "", derr
		}
		targetPath := filepath.Join(resolvedDir, filepath.Base(path))
		if !fsutil.IsWithin(targetPath, allowedRoot) {
			return "", &frontmatter.ParseError{Message: fmt.Sprintf("%s resolves outside allowed root: %s", kind, filepath.Base(path))}
		}
		return scopeRoot.ReadRegularUTF8(targetPath)
	}
	// Open the resolved in-scope target with O_NOFOLLOW inside os.Root so
	// legitimate in-scope absolute symlinks work while FIFOs and races fail closed.
	return scopeRoot.ReadRegularUTF8(resolved)
}

type cachedRaw struct {
	src     *Source
	extends []string
}

func validateFilename(base string, partial bool) error {
	re := SourceFilenameRe
	kind := "source"
	if partial {
		re = PartialFilenameRe
		kind = "partial"
	}
	if !re.MatchString(base) {
		return &frontmatter.ParseError{Message: fmt.Sprintf("%s filename must match %s (got %q)", kind, re.String(), base)}
	}
	return nil
}

func parseSingle(path, root string, knownTargets map[string]bool, partial bool, allowedRoot string, scopeRoot *fsutil.ScopeRoot) (cachedRaw, error) {
	kind := "source"
	if partial {
		kind = "partial"
	}
	base := filepath.Base(path)
	if err := validateFilename(base, partial); err != nil {
		return cachedRaw{}, err
	}
	rawText, err := readSourceFile(path, kind, partial, allowedRoot, scopeRoot)
	if err != nil {
		return cachedRaw{}, err
	}
	relPath := base
	if absPath, err1 := filepath.Abs(path); err1 == nil {
		if absRoot, err2 := filepath.Abs(root); err2 == nil {
			if rel, err3 := filepath.Rel(absRoot, absPath); err3 == nil && !strings.HasPrefix(rel, "..") {
				relPath = rel
			}
		}
	}
	return parseSingleText(path, base, relPath, rawText, knownTargets, partial)
}

func parseSingleText(path, base, relPath, rawText string, knownTargets map[string]bool, partial bool) (cachedRaw, error) {
	fmText, body, err := frontmatter.Split(rawText)
	if err != nil {
		return cachedRaw{}, err
	}
	fm, err := frontmatter.ParseMapping(fmText)
	if err != nil {
		return cachedRaw{}, err
	}
	var extendsList []string
	if extNode := frontmatter.MapGet(fm, "extends"); extNode != nil {
		extendsList, err = ParseExtends(extNode)
		if err != nil {
			return cachedRaw{}, err
		}
	}
	if !partial && len(extendsList) == 0 && strings.TrimSpace(body) == "" {
		return cachedRaw{}, &frontmatter.ParseError{Message: "body must contain non-whitespace content"}
	}
	if partial && strings.Count(body, BodySlot) > 1 {
		return cachedRaw{}, &frontmatter.ParseError{Message: "partial body may contain at most one {{BODY}} placeholder"}
	}
	src := &Source{
		Path:              path,
		Name:              strings.TrimSuffix(base, filepath.Ext(base)),
		RelPath:           relPath,
		SharedFrontmatter: frontmatter.NewMapping(),
		Body:              body,
		Targets:           make(map[string]*TargetBlock),
		DisabledTargets:   make(map[string]bool),
	}
	populateSourceFields(src, fm, knownTargets)
	if partial && (len(src.Errors) > 0 || len(src.Warnings) > 0) {
		var first string
		if len(src.Errors) > 0 {
			first = src.Errors[0]
		} else {
			first = src.Warnings[0]
		}
		return cachedRaw{}, &frontmatter.ParseError{Message: fmt.Sprintf("invalid partial %s: %s", base, first)}
	}
	return cachedRaw{src: src, extends: extendsList}, nil
}

type bodyFolder struct {
	before     []string
	after      []string // stored inside-out; emit in reverse
	beforeTail string   // up to len(BodySlot)-1 trailing bytes of before
	afterHead  string   // up to len(BodySlot)-1 leading bytes of innermost after
	hasSlot    bool
	totalBytes int64
}

func prefixBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func suffixBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func (f *bodyFolder) addBytes(n int) error {
	f.totalBytes += int64(n)
	slotBytes := int64(0)
	if f.hasSlot {
		slotBytes = int64(len(BodySlot))
	}
	if f.totalBytes+slotBytes > fsutil.MaxFileBytes {
		return &frontmatter.ParseError{Message: fmt.Sprintf("merged body exceeds maximum size (%d bytes)", fsutil.MaxFileBytes)}
	}
	return nil
}

func (f *bodyFolder) pushBefore(s string) error {
	if s == "" {
		return nil
	}
	if err := f.addBytes(len(s)); err != nil {
		return err
	}
	f.before = append(f.before, s)
	const win = len(BodySlot) - 1
	if len(s) >= win {
		f.beforeTail = s[len(s)-win:]
	} else {
		f.beforeTail = suffixBytes(f.beforeTail+s, win)
	}
	return nil
}

func (f *bodyFolder) pushAfter(s string) error {
	if s == "" {
		return nil
	}
	if err := f.addBytes(len(s)); err != nil {
		return err
	}
	f.after = append(f.after, s)
	const win = len(BodySlot) - 1
	if len(s) >= win {
		f.afterHead = s[:win]
	} else {
		f.afterHead = prefixBytes(s+f.afterHead, win)
	}
	return nil
}

func (f *bodyFolder) trimBeforeRightNewlines() {
	for len(f.before) > 0 {
		last := f.before[len(f.before)-1]
		trimmed := strings.TrimRight(last, "\n")
		if trimmed == last {
			break
		}
		f.totalBytes -= int64(len(last) - len(trimmed))
		if trimmed != "" {
			f.before[len(f.before)-1] = trimmed
			break
		}
		f.before = f.before[:len(f.before)-1]
	}
	const win = len(BodySlot) - 1
	var tail string
	for _, s := range slices.Backward(f.before) {
		if len(tail) >= win {
			break
		}
		need := win - len(tail)
		if len(s) > need {
			s = s[len(s)-need:]
		}
		tail = s + tail
	}
	f.beforeTail = tail
}

func (f *bodyFolder) step(childBody string, isPartial bool) error {
	cStripped := strings.TrimSpace(childBody)
	if f.totalBytes == 0 && !f.hasSlot {
		if cStripped == "" {
			return nil
		}
		if left, right, ok := strings.Cut(childBody, BodySlot); ok {
			f.hasSlot = true
			if err := f.pushBefore(left); err != nil {
				return err
			}
			return f.pushAfter(right)
		}
		return f.pushBefore(childBody)
	}
	if !f.hasSlot {
		if cStripped == "" {
			return nil
		}
		cTrimmed := strings.Trim(childBody, "\n")
		f.trimBeforeRightNewlines()
		if f.totalBytes > 0 {
			if err := f.pushBefore("\n\n"); err != nil {
				return err
			}
		}
		if left, right, ok := strings.Cut(cTrimmed, BodySlot); ok {
			f.hasSlot = true
			if err := f.pushBefore(left); err != nil {
				return err
			}
			return f.pushAfter(right)
		}
		return f.pushBefore(cTrimmed)
	}
	if cStripped == "" {
		if !isPartial {
			return &frontmatter.ParseError{Message: "body must contain non-whitespace content when partial uses {{BODY}}"}
		}
		return nil
	}
	cTrimmed := strings.Trim(childBody, "\n")
	if !isPartial {
		f.hasSlot = false
		return f.pushBefore(cTrimmed)
	}
	const win = len(BodySlot) - 1
	if left, right, ok := strings.Cut(cTrimmed, BodySlot); ok {
		if strings.Contains(f.beforeTail+prefixBytes(left, win), BodySlot) ||
			strings.Contains(suffixBytes(right, win)+f.afterHead, BodySlot) {
			return &frontmatter.ParseError{Message: "merged partial body may contain at most one {{BODY}} placeholder"}
		}
		if err := f.pushBefore(left); err != nil {
			return err
		}
		return f.pushAfter(right)
	}
	if strings.Contains(f.beforeTail+prefixBytes(cTrimmed, win), BodySlot) {
		return &frontmatter.ParseError{Message: "merged partial body may contain at most one {{BODY}} placeholder"}
	}
	if err := f.pushBefore(cTrimmed); err != nil {
		return err
	}
	return f.pushBefore("\n\n")
}

func (f *bodyFolder) build() string {
	size := int(f.totalBytes)
	if f.hasSlot {
		size += len(BodySlot)
	}
	var b strings.Builder
	b.Grow(size)
	for _, s := range f.before {
		b.WriteString(s)
	}
	if f.hasSlot {
		b.WriteString(BodySlot)
	}
	for _, s := range slices.Backward(f.after) {
		b.WriteString(s)
	}
	return strings.Trim(b.String(), "\n")
}

type pendingTarget struct {
	fm          *yaml.Node
	builder     *frontmatter.MapBuilder
	output      string
	hasOutput   bool
	appendRaw   string
	appendParts []string
	appendBytes int64
}

func (pt *pendingTarget) addAppend(raw string) error {
	if raw == "" {
		return nil
	}
	if len(pt.appendParts) == 0 && pt.appendRaw == "" {
		if int64(len(raw)) > fsutil.MaxFileBytes {
			return &frontmatter.ParseError{Message: fmt.Sprintf("merged APPEND_BODY exceeds maximum size (%d bytes)", fsutil.MaxFileBytes)}
		}
		pt.appendRaw = raw
		return nil
	}
	tail := strings.Trim(raw, "\n")
	if tail == "" {
		return nil
	}
	if len(pt.appendParts) == 0 {
		head := strings.TrimRight(pt.appendRaw, "\n")
		if head == "" {
			if int64(len(tail)) > fsutil.MaxFileBytes {
				return &frontmatter.ParseError{Message: fmt.Sprintf("merged APPEND_BODY exceeds maximum size (%d bytes)", fsutil.MaxFileBytes)}
			}
			pt.appendRaw = tail
			return nil
		}
		pt.appendParts = []string{head}
		pt.appendBytes = int64(len(head))
		pt.appendRaw = ""
	}
	pt.appendBytes += 2 + int64(len(tail))
	if pt.appendBytes > fsutil.MaxFileBytes {
		return &frontmatter.ParseError{Message: fmt.Sprintf("merged APPEND_BODY exceeds maximum size (%d bytes)", fsutil.MaxFileBytes)}
	}
	pt.appendParts = append(pt.appendParts, tail)
	return nil
}

func (pt *pendingTarget) buildAppend() string {
	if len(pt.appendParts) == 0 {
		return pt.appendRaw
	}
	var b strings.Builder
	b.Grow(int(pt.appendBytes))
	for i, part := range pt.appendParts {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(part)
	}
	return b.String()
}

func applyMappingShallow(builder *frontmatter.MapBuilder, m *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		builder.Set(m.Content[i], m.Content[i+1])
	}
}

func mergeTargetStep(active map[string]*pendingTarget, disabled map[string]bool, s *Source) error {
	for k := range s.DisabledTargets {
		delete(active, k)
		disabled[k] = true
	}
	for _, tname := range slices.Sorted(maps.Keys(s.Targets)) {
		blk := s.Targets[tname]
		delete(disabled, tname)
		pt, ok := active[tname]
		if !ok {
			fm := frontmatter.NewMapping()
			pt = &pendingTarget{fm: fm, builder: frontmatter.NewMapBuilder(fm)}
			active[tname] = pt
		}
		applyMappingShallow(pt.builder, blk.Frontmatter)
		if blk.HasOutput {
			pt.output = blk.Output
			pt.hasOutput = true
		}
		if err := pt.addAppend(blk.AppendBody); err != nil {
			return err
		}
	}
	return nil
}

type foldedChain struct {
	shared        *yaml.Node
	active        map[string]*pendingTarget
	sortedTargets []string
	disabled      map[string]bool
	body          bodyFolder
}

func foldChain(chain []*Source, leaf *Source, partial bool) (*foldedChain, error) {
	shared := frontmatter.NewMapping()
	sharedBuilder := frontmatter.NewMapBuilder(shared)
	active := make(map[string]*pendingTarget)
	disabled := make(map[string]bool)
	var body bodyFolder

	apply := func(s *Source, stepIsPartial bool) error {
		applyMappingShallow(sharedBuilder, s.SharedFrontmatter)
		if err := mergeTargetStep(active, disabled, s); err != nil {
			return err
		}
		return body.step(s.Body, stepIsPartial)
	}

	for _, anc := range chain {
		if err := apply(anc, true); err != nil {
			return nil, err
		}
	}
	if leaf != nil {
		if err := apply(leaf, partial); err != nil {
			return nil, err
		}
	}
	if !partial && body.totalBytes == 0 && !body.hasSlot {
		return nil, &frontmatter.ParseError{Message: "body must contain non-whitespace content"}
	}

	sortedTargets := slices.Sorted(maps.Keys(active))
	nodes := make([]*yaml.Node, 0, 1+len(sortedTargets))
	nodes = append(nodes, shared)
	for _, tname := range sortedTargets {
		nodes = append(nodes, active[tname].fm)
	}
	if err := frontmatter.ValidateNodes(frontmatter.MaxDepth, nodes...); err != nil {
		return nil, &frontmatter.ParseError{Message: fmt.Sprintf("merged frontmatter invalid: %v", err)}
	}
	return &foldedChain{
		shared:        shared,
		active:        active,
		sortedTargets: sortedTargets,
		disabled:      disabled,
		body:          body,
	}, nil
}

// validateChain validates a partial ancestor chain in a single linear pass
// without cloning YAML ASTs or allocating merged body strings.
func validateChain(chain []*Source) error {
	_, err := foldChain(chain, nil, true)
	return err
}

// mergeChain folds chain and leaf in a single linear pass, cloning only the
// winning YAML nodes and assembling the merged body strings once.
func mergeChain(chain []*Source, leaf *Source) (*Source, error) {
	folded, err := foldChain(chain, leaf, false)
	if err != nil {
		return nil, err
	}
	mergedTargets := make(map[string]*TargetBlock, len(folded.sortedTargets))
	for _, tname := range folded.sortedTargets {
		pt := folded.active[tname]
		mergedTargets[tname] = &TargetBlock{
			Frontmatter: frontmatter.CloneNode(pt.fm),
			Output:      pt.output,
			HasOutput:   pt.hasOutput,
			AppendBody:  pt.buildAppend(),
		}
	}
	var warnings, errs []string
	for _, anc := range chain {
		warnings = dedupStrings(warnings, anc.Warnings)
		errs = dedupStrings(errs, anc.Errors)
	}
	warnings = dedupStrings(warnings, leaf.Warnings)
	errs = dedupStrings(errs, leaf.Errors)
	return &Source{
		Path:              leaf.Path,
		Name:              leaf.Name,
		RelPath:           leaf.RelPath,
		SharedFrontmatter: frontmatter.CloneNode(folded.shared),
		Body:              folded.body.build(),
		Targets:           mergedTargets,
		Warnings:          warnings,
		Errors:            errs,
		DisabledTargets:   folded.disabled,
	}, nil
}

func dedupStrings(a, b []string) []string {
	var out []string
	seen := make(map[string]bool, len(a)+len(b))
	for _, s := range a {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
