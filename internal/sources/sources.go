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
func (e PathError) Error() string {
	if e.Path != "" {
		return e.Path + ": " + e.Message
	}
	return e.Message
}

// Unwrap returns the underlying error associated with this PathError.
func (e PathError) Unwrap() error { return e.Err }

// TargetBlock holds one target's parsed frontmatter overrides and directives.
type TargetBlock struct {
	Frontmatter *yaml.Node
	Output      string
	HasOutput   bool
	AppendBody  string
}

// Clone returns a deep copy of tb.
func (tb *TargetBlock) Clone() *TargetBlock {
	return &TargetBlock{
		Frontmatter: frontmatter.CloneNode(tb.Frontmatter),
		Output:      tb.Output,
		HasOutput:   tb.HasOutput,
		AppendBody:  tb.AppendBody,
	}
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

func parseSingle(path, root string, knownTargets map[string]bool, partial bool, allowedRoot string, scopeRoot *fsutil.ScopeRoot) (cachedRaw, error) {
	re := SourceFilenameRe
	kind := "source"
	if partial {
		re = PartialFilenameRe
		kind = "partial"
	}
	base := filepath.Base(path)
	if !re.MatchString(base) {
		return cachedRaw{}, &frontmatter.ParseError{Message: fmt.Sprintf("%s filename must match %s (got %q)", kind, re.String(), base)}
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
	re := SourceFilenameRe
	kind := "source"
	if partial {
		re = PartialFilenameRe
		kind = "partial"
	}
	if !re.MatchString(base) {
		return cachedRaw{}, &frontmatter.ParseError{Message: fmt.Sprintf("%s filename must match %s (got %q)", kind, re.String(), base)}
	}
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

func mergeBody(baseBody, childBody string, isPartial bool) (string, error) {
	cStripped := strings.TrimSpace(childBody)
	if strings.TrimSpace(baseBody) == "" {
		if cStripped == "" {
			return "", nil
		}
		return childBody, nil
	}
	if !strings.Contains(baseBody, BodySlot) {
		if cStripped == "" {
			return baseBody, nil
		}
		return frontmatter.ComputeBody(baseBody, childBody), nil
	}
	if cStripped == "" {
		if !isPartial {
			return "", &frontmatter.ParseError{Message: "body must contain non-whitespace content when partial uses {{BODY}}"}
		}
		return baseBody, nil
	}
	cTrimmed := strings.Trim(childBody, "\n")
	replacement := cTrimmed
	if isPartial && !strings.Contains(childBody, BodySlot) {
		replacement = cTrimmed + "\n\n" + BodySlot
	}
	merged := strings.Trim(strings.Replace(baseBody, BodySlot, replacement, 1), "\n")
	if isPartial && strings.Count(merged, BodySlot) > 1 {
		return "", &frontmatter.ParseError{Message: "merged partial body may contain at most one {{BODY}} placeholder"}
	}
	return merged, nil
}

// MergeSources combines base and child sources with child taking precedence.
func MergeSources(base, child *Source, isPartial bool) (*Source, error) {
	shared := frontmatter.MergeMappings(base.SharedFrontmatter, child.SharedFrontmatter)
	mergedTargets := make(map[string]*TargetBlock, len(base.Targets)+len(child.Targets))
	for k, v := range base.Targets {
		if !child.DisabledTargets[k] {
			mergedTargets[k] = v.Clone()
		}
	}
	for tname, cblock := range child.Targets {
		if bblock, exists := mergedTargets[tname]; exists {
			appendBody := cblock.AppendBody
			if bblock.AppendBody != "" {
				appendBody = frontmatter.ComputeBody(bblock.AppendBody, cblock.AppendBody)
			}
			out := bblock.Output
			hasOut := bblock.HasOutput
			if cblock.HasOutput {
				out = cblock.Output
				hasOut = true
			}
			mergedTargets[tname] = &TargetBlock{
				Frontmatter: frontmatter.MergeMappings(bblock.Frontmatter, cblock.Frontmatter),
				Output:      out,
				HasOutput:   hasOut,
				AppendBody:  appendBody,
			}
		} else {
			mergedTargets[tname] = cblock.Clone()
		}
	}
	body, err := mergeBody(base.Body, child.Body, isPartial)
	if err != nil {
		return nil, err
	}
	disabled := make(map[string]bool)
	for k := range base.DisabledTargets {
		if _, enabled := child.Targets[k]; !enabled {
			disabled[k] = true
		}
	}
	for k := range child.DisabledTargets {
		disabled[k] = true
	}
	return &Source{
		Path:              child.Path,
		Name:              child.Name,
		RelPath:           child.RelPath,
		SharedFrontmatter: shared,
		Body:              body,
		Targets:           mergedTargets,
		Warnings:          dedupStrings(base.Warnings, child.Warnings),
		Errors:            dedupStrings(base.Errors, child.Errors),
		DisabledTargets:   disabled,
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
