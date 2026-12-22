package render

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// EncodeTOML serializes a YAML mapping node as deterministic TOML v1.0,
// preserving key order and using multiline basic strings for multi-line values.
func EncodeTOML(mapping *yaml.Node) (string, error) {
	if mapping == nil {
		return "", nil
	}
	if mapping.Kind != yaml.MappingNode {
		return "", errors.New("top-level TOML value must be a mapping")
	}
	var b strings.Builder
	if err := writeTOMLTable(&b, nil, mapping, false); err != nil {
		return "", err
	}
	return b.String(), nil
}

func writeTOMLTable(b *strings.Builder, prefix []string, mapping *yaml.Node, emitHeader bool) error {
	if emitHeader {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteByte('[')
		b.WriteString(formatTOMLPath(prefix))
		b.WriteString("]\n")
	}
	type subTable struct {
		path []string
		node *yaml.Node
	}
	type arrayTable struct {
		path  []string
		items []*yaml.Node
	}
	var subs []subTable
	var arrays []arrayTable

	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keyNode := mapping.Content[i]
		valNode := mapping.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return fmt.Errorf("TOML key must be a string (got tag %s)", keyNode.Tag)
		}
		key := keyNode.Value
		nextPath := make([]string, len(prefix)+1)
		copy(nextPath, prefix)
		nextPath[len(prefix)] = key

		switch {
		case valNode.Kind == yaml.MappingNode:
			if len(valNode.Content) == 0 {
				b.WriteString(formatTOMLKey(key))
				b.WriteString(" = {}\n")
			} else {
				subs = append(subs, subTable{path: nextPath, node: valNode})
			}
		case isArrayOfTables(valNode):
			arrays = append(arrays, arrayTable{path: nextPath, items: valNode.Content})
		default:
			formatted, err := formatTOMLValue(valNode)
			if err != nil {
				return err
			}
			b.WriteString(formatTOMLKey(key))
			b.WriteString(" = ")
			b.WriteString(formatted)
			b.WriteByte('\n')
		}
	}

	for _, sub := range subs {
		if err := writeTOMLTable(b, sub.path, sub.node, true); err != nil {
			return err
		}
	}
	for _, arr := range arrays {
		for _, item := range arr.items {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("[[")
			b.WriteString(formatTOMLPath(arr.path))
			b.WriteString("]]\n")
			if err := writeTOMLTable(b, arr.path, item, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func isArrayOfTables(n *yaml.Node) bool {
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		return false
	}
	for _, item := range n.Content {
		if item.Kind != yaml.MappingNode {
			return false
		}
	}
	return true
}

func formatTOMLPath(parts []string) string {
	formatted := make([]string, len(parts))
	for i, p := range parts {
		formatted[i] = formatTOMLKey(p)
	}
	return strings.Join(formatted, ".")
}

func formatTOMLKey(key string) string {
	if isBareTOMLKey(key) {
		return key
	}
	return formatTOMLBasicString(key)
}

func isBareTOMLKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		c := key[i]
		isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func formatTOMLValue(n *yaml.Node) (string, error) {
	if n == nil {
		return "", errors.New("TOML does not support null values")
	}
	switch n.Kind {
	case yaml.AliasNode:
		return "", errors.New("YAML aliases are not supported")
	case yaml.ScalarNode:
		return formatTOMLScalar(n)
	case yaml.SequenceNode:
		items := make([]string, 0, len(n.Content))
		for _, item := range n.Content {
			s, err := formatTOMLValue(item)
			if err != nil {
				return "", err
			}
			items = append(items, s)
		}
		return "[" + strings.Join(items, ", ") + "]", nil
	case yaml.MappingNode:
		return formatTOMLInlineTable(n)
	default:
		return "", fmt.Errorf("unsupported YAML node kind: %d", n.Kind)
	}
}

func formatTOMLInlineTable(n *yaml.Node) (string, error) {
	if len(n.Content) == 0 {
		return "{}", nil
	}
	pairs := make([]string, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		v := n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			return "", fmt.Errorf("TOML inline table key must be a string (got tag %s)", k.Tag)
		}
		val, err := formatTOMLValue(v)
		if err != nil {
			return "", err
		}
		pairs = append(pairs, formatTOMLKey(k.Value)+" = "+val)
	}
	return "{ " + strings.Join(pairs, ", ") + " }", nil
}

func formatTOMLScalar(n *yaml.Node) (string, error) {
	switch n.Tag {
	case "!!null":
		return "", errors.New("TOML does not support null values")
	case "!!bool":
		switch strings.ToLower(n.Value) {
		case "true", "yes", "on":
			return "true", nil
		case "false", "no", "off":
			return "false", nil
		default:
			return "", fmt.Errorf("invalid boolean value %q", n.Value)
		}
	case "!!int":
		val, err := parseYAMLInt(n.Value)
		if err != nil {
			return "", err
		}
		return val, nil
	case "!!float":
		return formatTOMLFloat(n.Value)
	case "!!timestamp":
		if _, err := time.Parse(time.RFC3339Nano, n.Value); err == nil {
			return n.Value, nil
		}
		if _, err := time.Parse("2006-01-02", n.Value); err == nil {
			return n.Value, nil
		}
		return formatTOMLBasicString(n.Value), nil
	case "!!str":
		if !utf8.ValidString(n.Value) {
			return "", errors.New("string is not valid UTF-8")
		}
		if strings.ContainsRune(n.Value, '\n') {
			return formatTOMLMultilineString(n.Value), nil
		}
		return formatTOMLBasicString(n.Value), nil
	default:
		return "", fmt.Errorf("unsupported YAML scalar tag %q", n.Tag)
	}
}

func parseYAMLInt(raw string) (string, error) {
	clean := strings.ReplaceAll(raw, "_", "")
	if v, err := strconv.ParseInt(clean, 0, 64); err == nil {
		return strconv.FormatInt(v, 10), nil
	}
	return "", fmt.Errorf("integer value %q out of signed 64-bit TOML range", raw)
}

func formatTOMLFloat(raw string) (string, error) {
	clean := strings.ReplaceAll(raw, "_", "")
	switch strings.ToLower(clean) {
	case ".nan":
		return "nan", nil
	case ".inf", "+.inf":
		return "inf", nil
	case "-.inf":
		return "-inf", nil
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return "", fmt.Errorf("invalid float value %q: %w", raw, err)
	}
	switch {
	case math.IsNaN(f):
		return "nan", nil
	case math.IsInf(f, 1):
		return "inf", nil
	case math.IsInf(f, -1):
		return "-inf", nil
	}
	out := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(out, ".eE") {
		out += ".0"
	}
	return out, nil
}

func formatTOMLBasicString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		writeTOMLEscapedRune(&b, r, false)
	}
	b.WriteByte('"')
	return b.String()
}

func formatTOMLMultilineString(s string) string {
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	var b strings.Builder
	b.Grow(len(norm) + 8)
	b.WriteString(`"""` + "\n")
	runes := []rune(norm)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '"' {
			// Escape quote runs of 3+ or quotes sitting directly at the closing delimiter.
			count := 0
			for i+count < len(runes) && runes[i+count] == '"' {
				count++
			}
			atEnd := i+count == len(runes)
			if count >= 3 || atEnd {
				for j := range count {
					if atEnd || j%3 == 2 {
						b.WriteString(`\"`)
					} else {
						b.WriteByte('"')
					}
				}
				i += count - 1
				continue
			}
			b.WriteByte('"')
			continue
		}
		writeTOMLEscapedRune(&b, r, true)
	}
	b.WriteString(`"""`)
	return b.String()
}

func writeTOMLEscapedRune(b *strings.Builder, r rune, multiline bool) {
	switch r {
	case '\\':
		b.WriteString(`\\`)
	case '"':
		b.WriteString(`\"`)
	case '\b':
		b.WriteString(`\b`)
	case '\t':
		b.WriteByte('\t')
	case '\n':
		if multiline {
			b.WriteByte('\n')
		} else {
			b.WriteString(`\n`)
		}
	case '\f':
		b.WriteString(`\f`)
	case '\r':
		b.WriteString(`\r`)
	default:
		if r < 0x20 || r == 0x7F {
			_, _ = fmt.Fprintf(b, `\u%04X`, r)
		} else {
			b.WriteRune(r)
		}
	}
}
