package render

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v4"
)

// EncodeTOML validates a YAML mapping node and serializes it as deterministic
// TOML using github.com/pelletier/go-toml/v2.
func EncodeTOML(mapping *yaml.Node) (string, error) {
	if mapping == nil {
		return "", nil
	}
	if mapping.Kind != yaml.MappingNode {
		return "", errors.New("top-level TOML value must be a mapping")
	}
	val, err := yamlMappingToGo(mapping)
	if err != nil {
		return "", err
	}
	out, err := toml.Marshal(val)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// EncodeTOMLWithBody converts mapping directly to a Go map, sets bodyKey to body
// without cloning the YAML AST, and serializes the result as deterministic TOML.
func EncodeTOMLWithBody(mapping *yaml.Node, bodyKey, body string) (string, error) {
	var val map[string]any
	if mapping == nil {
		val = make(map[string]any, 1)
	} else {
		if mapping.Kind != yaml.MappingNode {
			return "", errors.New("top-level TOML value must be a mapping")
		}
		var err error
		val, err = yamlMappingToGo(mapping)
		if err != nil {
			return "", err
		}
	}
	if !utf8.ValidString(bodyKey) {
		return "", errors.New("TOML key is not valid UTF-8")
	}
	if !utf8.ValidString(body) {
		return "", errors.New("string is not valid UTF-8")
	}
	val[bodyKey] = body
	out, err := toml.Marshal(val)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func yamlMappingToGo(mapping *yaml.Node) (map[string]any, error) {
	out := make(map[string]any, len(mapping.Content)/2)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keyNode := mapping.Content[i]
		valNode := mapping.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return nil, fmt.Errorf("TOML key must be a string (got tag %s)", keyNode.Tag)
		}
		if !utf8.ValidString(keyNode.Value) {
			return nil, errors.New("TOML key is not valid UTF-8")
		}
		val, err := yamlNodeToGo(valNode)
		if err != nil {
			return nil, err
		}
		out[keyNode.Value] = val
	}
	return out, nil
}

func yamlNodeToGo(n *yaml.Node) (any, error) {
	if n == nil {
		return nil, errors.New("TOML does not support null values")
	}
	switch n.Kind {
	case yaml.AliasNode:
		return nil, errors.New("YAML aliases are not supported")
	case yaml.MappingNode:
		return yamlMappingToGo(n)
	case yaml.SequenceNode:
		items := make([]any, 0, len(n.Content))
		for _, item := range n.Content {
			val, err := yamlNodeToGo(item)
			if err != nil {
				return nil, err
			}
			items = append(items, val)
		}
		return items, nil
	case yaml.ScalarNode:
		return yamlScalarToGo(n)
	default:
		return nil, fmt.Errorf("unsupported YAML node kind: %d", n.Kind)
	}
}

func yamlScalarToGo(n *yaml.Node) (any, error) {
	switch n.Tag {
	case "!!null":
		return nil, errors.New("TOML does not support null values")
	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return nil, fmt.Errorf("invalid boolean value %q: %w", n.Value, err)
		}
		return b, nil
	case "!!int":
		var v int64
		if err := n.Decode(&v); err != nil {
			return nil, fmt.Errorf("integer value %q out of signed 64-bit TOML range: %w", n.Value, err)
		}
		return v, nil
	case "!!float":
		var f float64
		if err := n.Decode(&f); err != nil {
			return nil, fmt.Errorf("invalid float value %q: %w", n.Value, err)
		}
		return f, nil
	case "!!timestamp":
		if t, err := time.Parse(time.RFC3339Nano, n.Value); err == nil {
			return t, nil
		}
		if t, err := time.Parse("2006-01-02", n.Value); err == nil {
			return toml.LocalDate{Year: t.Year(), Month: int(t.Month()), Day: t.Day()}, nil
		}
		if !utf8.ValidString(n.Value) {
			return nil, errors.New("string is not valid UTF-8")
		}
		return n.Value, nil
	case "!!str":
		if !utf8.ValidString(n.Value) {
			return nil, errors.New("string is not valid UTF-8")
		}
		return n.Value, nil
	default:
		return nil, fmt.Errorf("unsupported YAML scalar tag %q", n.Tag)
	}
}
