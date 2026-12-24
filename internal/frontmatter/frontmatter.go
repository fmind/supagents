// Package frontmatter provides Markdown frontmatter splitting, alias-free YAML
// node parsing, deep cloning/merging, and partial extends validation.
package frontmatter

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/aliasdata"
	"go.yaml.in/yaml/v4/plugin/loaderlimits"
)

const (
	// BodySlot is the placeholder substituted with child instructions in partials.
	BodySlot = "{{BODY}}"
	// MaxDepth bounds YAML nesting depth to guard against deeply nested payloads.
	MaxDepth = 64
	// MaxFrontmatterBytes bounds raw frontmatter YAML byte size before parsing.
	MaxFrontmatterBytes = 1 << 20
	// MaxNodes bounds total YAML node count to guard against expansion DoS.
	MaxNodes = 100_000
)

var (
	// SourceFilenameRe matches valid concrete source filenames.
	SourceFilenameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*\.md$`)
	// PartialFilenameRe matches valid partial filenames.
	PartialFilenameRe = regexp.MustCompile(`^_[a-z0-9][a-z0-9_-]*\.md$`)
	// Directives lists recognized uppercase target directives.
	Directives = []string{"OUTPUT", "APPEND_BODY"}
)

// ParseError reports a malformed source or partial that must be skipped.
type ParseError struct {
	Message string
}

func (e *ParseError) Error() string { return e.Message }

// InheritedPartialError reports failure caused by an already-reported partial error.
type InheritedPartialError struct {
	Message string
}

func (e *InheritedPartialError) Error() string { return e.Message }

// Unwrap returns a ParseError view so callers checking *ParseError also match.
func (e *InheritedPartialError) Unwrap() error { return &ParseError{Message: e.Message} }

// IsUpperKey reports whether s has at least one uppercase letter and no lowercase letters.
// This matches Python's str.isupper() semantics for target and directive keys.
func IsUpperKey(s string) bool {
	hasUpper := false
	for _, r := range s {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			hasUpper = true
		}
	}
	return hasUpper
}

func nextLine(s string, pos int) (line string, next int, ok bool) {
	if pos >= len(s) {
		return "", pos, false
	}
	nl := strings.IndexByte(s[pos:], '\n')
	if nl < 0 {
		return s[pos:], len(s), true
	}
	return s[pos : pos+nl], pos + nl + 1, true
}

// Split separates Markdown text into its YAML frontmatter block and trimmed body
// without splitting the entire body into a slice of lines.
func Split(text string) (frontmatterYAML, body string, err error) {
	cleaned := strings.TrimPrefix(text, "\ufeff")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	first, pos, ok := nextLine(cleaned, 0)
	if !ok || strings.TrimRight(first, " \t") != "---" {
		return "", "", &ParseError{Message: "source must begin with '---' frontmatter delimiter"}
	}
	fmStart := pos
	for {
		lineStart := pos
		line, next, ok := nextLine(cleaned, pos)
		if !ok {
			return "", "", &ParseError{Message: "missing closing '---' frontmatter delimiter"}
		}
		if strings.TrimRight(line, " \t") == "---" {
			fmEnd := lineStart
			if fmEnd > fmStart && cleaned[fmEnd-1] == '\n' {
				fmEnd--
			}
			fm := cleaned[fmStart:fmEnd]
			body := strings.Trim(cleaned[next:], "\n")
			return fm, body, nil
		}
		pos = next
	}
}

// ValidateNode rejects YAML aliases, nesting deeper than maxDepth, and node counts above MaxNodes.
func ValidateNode(n *yaml.Node, maxDepth int) error {
	count := 0
	return validateNodeDepth(n, 0, maxDepth, &count)
}

func canonicalScalarKey(k *yaml.Node) (string, error) {
	switch k.Tag {
	case "!!null":
		return "null", nil
	case "!!bool":
		var b bool
		if err := k.Decode(&b); err != nil {
			return "", fmt.Errorf("invalid boolean mapping key %q: %w", k.Value, err)
		}
		return strconv.FormatBool(b), nil
	case "!!int":
		var iv int64
		if err := k.Decode(&iv); err == nil {
			return strconv.FormatInt(iv, 10), nil
		}
		var uv uint64
		if err := k.Decode(&uv); err == nil {
			return strconv.FormatUint(uv, 10), nil
		}
		return k.Value, nil
	case "!!float":
		var f float64
		if err := k.Decode(&f); err != nil {
			return "", fmt.Errorf("invalid float mapping key %q: %w", k.Value, err)
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	default:
		return k.Value, nil
	}
}

func validateMappingKeys(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	seen := make(map[string]struct{}, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind != yaml.ScalarNode {
			return errors.New("YAML mapping keys must be scalars")
		}
		id, err := canonicalScalarKey(k)
		if err != nil {
			return err
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("duplicate YAML mapping key %q", k.Value)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validateNodeDepth(n *yaml.Node, depth, maxDepth int, count *int) error {
	if n == nil {
		return nil
	}
	*count++
	if *count > MaxNodes {
		return fmt.Errorf("YAML exceeds maximum node count (%d)", MaxNodes)
	}
	if depth > maxDepth {
		return fmt.Errorf("YAML nesting exceeds maximum depth (%d)", maxDepth)
	}
	if n.Kind == yaml.AliasNode {
		return errors.New("YAML aliases are not supported")
	}
	if err := validateMappingKeys(n); err != nil {
		return err
	}
	for _, child := range n.Content {
		if err := validateNodeDepth(child, depth+1, maxDepth, count); err != nil {
			return err
		}
	}
	return nil
}

// NewMapping returns an empty YAML mapping node.
func NewMapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

// ParseMapping parses YAML text into a validated mapping node (empty on blank/null)
// with parse-time byte, depth, and alias limits.
func ParseMapping(text string) (*yaml.Node, error) {
	if len(text) > MaxFrontmatterBytes {
		return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: exceeds maximum size (%d bytes)", MaxFrontmatterBytes)}
	}
	if strings.TrimSpace(text) == "" {
		return NewMapping(), nil
	}
	aliasPlugin, err := aliasdata.New(aliasdata.WithDisable(true))
	if err != nil {
		return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: %v", err)}
	}
	loader, err := yaml.NewLoader(
		strings.NewReader(text),
		yaml.WithPlugin(
			loaderlimits.New(loaderlimits.DepthValue(MaxDepth)),
			aliasPlugin,
		),
	)
	if err != nil {
		return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: %v", err)}
	}
	var doc yaml.Node
	if err := loader.Load(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return NewMapping(), nil
		}
		msg := err.Error()
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "alias") && !strings.Contains(lower, "aliases") {
			return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: YAML aliases are not supported (%s)", msg)}
		}
		return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: %v", err)}
	}
	if err := ValidateNode(&doc, MaxDepth); err != nil {
		return nil, &ParseError{Message: fmt.Sprintf("invalid YAML frontmatter: %v", err)}
	}
	var extra yaml.Node
	if err := loader.Load(&extra); !errors.Is(err, io.EOF) {
		return nil, &ParseError{Message: "invalid YAML frontmatter: expected a single YAML document"}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return NewMapping(), nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return NewMapping(), nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, &ParseError{Message: "frontmatter must be a YAML mapping at the top level"}
	}
	return root, nil
}

// DumpYAML encodes a YAML node with 2-space indentation, preserving key order.
func DumpYAML(node *yaml.Node) (string, error) {
	if node == nil {
		return "", nil
	}
	if err := ValidateNode(node, MaxDepth); err != nil {
		return "", &ParseError{Message: fmt.Sprintf("frontmatter cannot be represented as YAML: %v", err)}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		_ = enc.Close()
		return "", &ParseError{Message: fmt.Sprintf("frontmatter cannot be represented as YAML: %v", err)}
	}
	if err := enc.Close(); err != nil {
		return "", &ParseError{Message: fmt.Sprintf("frontmatter cannot be represented as YAML: %v", err)}
	}
	return buf.String(), nil
}

// CloneNode returns a deep copy of n without alias sharing.
func CloneNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	cp := *n
	if n.Content != nil {
		cp.Content = make([]*yaml.Node, len(n.Content))
		for i, c := range n.Content {
			cp.Content[i] = CloneNode(c)
		}
	}
	return &cp
}

// MapIndex returns the index of key in mapping's Content slice, or -1 if absent.
func MapIndex(mapping *yaml.Node, key string) int {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return -1
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Kind == yaml.ScalarNode && mapping.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// MapGet returns the value node for key in mapping, or nil if absent.
func MapGet(mapping *yaml.Node, key string) *yaml.Node {
	idx := MapIndex(mapping, key)
	if idx < 0 {
		return nil
	}
	return mapping.Content[idx+1]
}

// MapSet inserts or replaces keyNode/valNode in mapping while preserving existing key order.
func MapSet(mapping, keyNode, valNode *yaml.Node) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return
	}
	if keyNode.Kind == yaml.ScalarNode {
		if idx := MapIndex(mapping, keyNode.Value); idx >= 0 {
			mapping.Content[idx+1] = valNode
			return
		}
	}
	mapping.Content = append(mapping.Content, keyNode, valNode)
}

// StringNode returns a scalar YAML string node, quoting scalar-like values
// (such as "true", "null", "123", or timestamps) so round-trip parsing keeps them strings.
func StringNode(s string) *yaml.Node {
	node := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: s,
	}
	if needsYAMLQuote(s) {
		node.Style = yaml.DoubleQuotedStyle
	}
	return node
}

func needsYAMLQuote(s string) bool {
	if s == "" {
		return true
	}
	var probe yaml.Node
	if err := yaml.Unmarshal([]byte(s), &probe); err != nil {
		return true
	}
	if probe.Kind != yaml.DocumentNode || len(probe.Content) == 0 {
		return true
	}
	child := probe.Content[0]
	return child.Kind != yaml.ScalarNode || child.Tag != "!!str" || child.Value != s
}

// MapBuilder inserts keys into a YAML mapping node in O(1) amortized time
// while preserving insertion order.
type MapBuilder struct {
	node  *yaml.Node
	index map[string]int
}

// NewMapBuilder wraps mapping (creating an empty mapping if nil) for O(N) construction.
func NewMapBuilder(mapping *yaml.Node) *MapBuilder {
	if mapping == nil {
		mapping = NewMapping()
	}
	idx := make(map[string]int, len(mapping.Content)/2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Kind == yaml.ScalarNode {
			idx[mapping.Content[i].Value] = i
		}
	}
	return &MapBuilder{node: mapping, index: idx}
}

// Set inserts or replaces keyNode/valNode in place while preserving key order.
func (b *MapBuilder) Set(keyNode, valNode *yaml.Node) {
	if keyNode.Kind == yaml.ScalarNode {
		if idx, ok := b.index[keyNode.Value]; ok {
			b.node.Content[idx+1] = valNode
			return
		}
		b.index[keyNode.Value] = len(b.node.Content)
	}
	b.node.Content = append(b.node.Content, keyNode, valNode)
}

// MergeMappings merges base and override mappings in O(N) without deep merging values.
// Base key order is preserved; override keys replace in place or append in order.
func MergeMappings(base, override *yaml.Node) *yaml.Node {
	capHint := 0
	if base != nil {
		capHint += len(base.Content)
	}
	if override != nil {
		capHint += len(override.Content)
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: make([]*yaml.Node, 0, capHint)}
	builder := NewMapBuilder(out)
	for _, m := range []*yaml.Node{base, override} {
		if m == nil || m.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			builder.Set(CloneNode(m.Content[i]), CloneNode(m.Content[i+1]))
		}
	}
	return out
}

// ComputeBody joins sharedBody and appendBody with one blank line when appendBody is non-blank.
func ComputeBody(sharedBody, appendBody string) string {
	tail := strings.Trim(appendBody, "\n")
	if tail == "" {
		return sharedBody
	}
	head := strings.TrimRight(sharedBody, "\n")
	if head == "" {
		return tail
	}
	return head + "\n\n" + tail
}

// ParseExtends normalizes and validates an extends partial reference or non-empty list.
func ParseExtends(node *yaml.Node) ([]string, error) {
	if node == nil {
		return nil, &ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
	}
	var rawItems []string
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag != "!!str" {
			return nil, &ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
		}
		rawItems = []string{node.Value}
	case yaml.SequenceNode:
		if len(node.Content) == 0 {
			return nil, &ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
		}
		rawItems = make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
				return nil, &ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
			}
			rawItems = append(rawItems, item.Value)
		}
	default:
		return nil, &ParseError{Message: "'extends' must be a partial name or non-empty list of partial names"}
	}

	out := make([]string, 0, len(rawItems))
	for _, raw := range rawItems {
		if raw == "" || raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, `/\`) {
			return nil, &ParseError{Message: fmt.Sprintf("invalid partial reference in 'extends': %q", raw)}
		}
		filename := raw
		if !strings.HasSuffix(filename, ".md") {
			filename += ".md"
		}
		if !PartialFilenameRe.MatchString(filename) {
			return nil, &ParseError{Message: fmt.Sprintf("invalid partial reference in 'extends': %q; expected '_name' or '_name.md'", raw)}
		}
		out = append(out, filename)
	}
	return out, nil
}
