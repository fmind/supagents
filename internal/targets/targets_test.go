package targets_test

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v7/internal/targets"
)

func TestBundledInvariants(t *testing.T) {
	t.Parallel()

	if len(targets.Bundled) == 0 {
		t.Fatal("Bundled must not be empty")
	}

	names := make([]string, 0, len(targets.Bundled))
	seen := make(map[string]bool, len(targets.Bundled))
	for _, spec := range targets.Bundled {
		if spec.Name == "" || spec.Name != strings.ToUpper(spec.Name) {
			t.Errorf("target name %q must be non-empty uppercase", spec.Name)
		}
		if seen[spec.Name] {
			t.Errorf("duplicate bundled target %q", spec.Name)
		}
		seen[spec.Name] = true
		names = append(names, spec.Name)

		if spec.GlobalPath == "" || spec.ProjectPath == "" {
			t.Errorf("target %s must define both GlobalPath and ProjectPath", spec.Name)
		}
		if spec.Format != "" && spec.Format != targets.FormatMarkdown && spec.Format != targets.FormatTOML {
			t.Errorf("target %s has invalid format %q", spec.Name, spec.Format)
		}
		if spec.Executable == "" {
			t.Errorf("target %s must declare an Executable", spec.Name)
		}
	}

	if !slices.IsSorted(names) {
		t.Errorf("Bundled targets must be sorted alphabetically, got %v", names)
	}
}

func TestByNameAndInitDefaults(t *testing.T) {
	t.Parallel()

	for _, want := range targets.Bundled {
		got, ok := targets.ByName(strings.ToLower(want.Name))
		if !ok || got.Name != want.Name {
			t.Fatalf("ByName(%q) = (%v, %v), want %s", strings.ToLower(want.Name), got.Name, ok, want.Name)
		}
		node := targets.InitDefaults(strings.ToLower(want.Name))
		if node == nil || node.Kind != yaml.MappingNode {
			t.Fatalf("InitDefaults(%s) returned %v, want MappingNode", want.Name, node)
		}
	}

	if _, ok := targets.ByName("DOES_NOT_EXIST"); ok {
		t.Fatal("ByName matched unknown target")
	}
	empty := targets.InitDefaults("DOES_NOT_EXIST")
	if empty == nil || empty.Kind != yaml.MappingNode || len(empty.Content) != 0 {
		t.Fatalf("InitDefaults(unknown) = %v, want empty MappingNode", empty)
	}
}
