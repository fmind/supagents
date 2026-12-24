package frontmatter_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v4/internal/frontmatter"
)

func TestSplit(t *testing.T) {
	t.Parallel()
	fm, body, err := frontmatter.Split("\ufeff---\r\nname: test\r\n---\r\n\r\nLine 1\r\nLine 2\r\n")
	if err != nil {
		t.Fatalf("Split failed: %v", err)
	}
	if fm != "name: test" {
		t.Errorf("fm = %q, want %q", fm, "name: test")
	}
	if body != "Line 1\nLine 2" {
		t.Errorf("body = %q, want %q", body, "Line 1\nLine 2")
	}

	if _, _, err := frontmatter.Split("no delim"); err == nil {
		t.Fatal("expected error for missing opening delimiter")
	}
	if _, _, err := frontmatter.Split("---\nname: test\n"); err == nil {
		t.Fatal("expected error for missing closing delimiter")
	}
}

func TestParseMappingRejectsAliasesAndDepth(t *testing.T) {
	t.Parallel()
	if _, err := frontmatter.ParseMapping("a: &a {k: v}\nb: *a\n"); err == nil || !strings.Contains(err.Error(), "aliases") {
		t.Fatalf("expected alias error, got %v", err)
	}
	deep := "a: " + strings.Repeat("[", frontmatter.MaxDepth+5) + "1" + strings.Repeat("]", frontmatter.MaxDepth+5)
	if _, err := frontmatter.ParseMapping(deep); err == nil {
		t.Fatal("expected depth error")
	}
	if _, err := frontmatter.ParseMapping("- item\n"); err == nil || !strings.Contains(err.Error(), "mapping") {
		t.Fatalf("expected mapping error, got %v", err)
	}
	if _, err := frontmatter.ParseMapping("name: a\nname: b\n"); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate top-level key error, got %v", err)
	}
	if _, err := frontmatter.ParseMapping("outer:\n  k: 1\n  k: 2\n"); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate nested key error, got %v", err)
	}
	empty, err := frontmatter.ParseMapping("   \n")
	if err != nil || len(empty.Content) != 0 {
		t.Fatalf("expected empty mapping, got (%v, %v)", empty, err)
	}
}

func TestParseExtends(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
		want []string
		err  bool
	}{
		{"single stem", "extends: _base", []string{"_base.md"}, false},
		{"single with ext", "extends: _base.md", []string{"_base.md"}, false},
		{"list", "extends: [_a, _b.md]", []string{"_a.md", "_b.md"}, false},
		{"non underscore", "extends: base", nil, true},
		{"traversal", "extends: ../_secret", nil, true},
		{"empty list", "extends: []", nil, true},
		{"int", "extends: 123", nil, true},
		{"padded", "extends: ' _base '", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := frontmatter.ParseMapping(tc.raw)
			if err != nil {
				t.Fatalf("ParseMapping(%q): %v", tc.raw, err)
			}
			got, err := frontmatter.ParseExtends(frontmatter.MapGet(m, "extends"))
			if (err != nil) != tc.err {
				t.Fatalf("ParseExtends err = %v, wantErr=%v", err, tc.err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStringNodeRoundTrip(t *testing.T) {
	t.Parallel()
	for _, val := range []string{"true", "null", "123", "2026-10-13", "my: tool", "reviewer"} {
		m := frontmatter.NewMapping()
		frontmatter.MapSet(m, frontmatter.StringNode("k"), frontmatter.StringNode(val))
		dumped, err := frontmatter.DumpYAML(m)
		if err != nil {
			t.Fatalf("DumpYAML(%q): %v", val, err)
		}
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(dumped), &doc); err != nil {
			t.Fatalf("Unmarshal(%q): %v", dumped, err)
		}
		got := frontmatter.MapGet(doc.Content[0], "k")
		if got == nil || got.Tag != "!!str" || got.Value != val {
			t.Fatalf("round-trip %q got %+v (yaml=%q)", val, got, dumped)
		}
	}
}

func TestIsUpperKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"CLAUDE", true},
		{"APPEND_BODY", true},
		{"MY_2", true},
		{"claude", false},
		{"Claude", false},
		{"123", false},
		{"", false},
	} {
		if got := frontmatter.IsUpperKey(tc.in); got != tc.want {
			t.Errorf("IsUpperKey(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func FuzzSplitFrontmatter(f *testing.F) {
	f.Add("---\nname: a\n---\nbody\n")
	f.Add("\ufeff---\r\n---\r\n")
	f.Add("plain")
	f.Fuzz(func(t *testing.T, input string) {
		fm, body, err := frontmatter.Split(input)
		if err != nil {
			return
		}
		if strings.ContainsRune(body, '\r') || strings.ContainsRune(fm, '\r') {
			t.Fatalf("CR leaked into split output: fm=%q body=%q", fm, body)
		}
	})
}

func TestMappingHelpersCloneMergeAndComputeBody(t *testing.T) {
	t.Parallel()

	if frontmatter.CloneNode(nil) != nil {
		t.Fatal("CloneNode(nil) must return nil")
	}
	if got := frontmatter.MapIndex(nil, "a"); got != -1 {
		t.Fatalf("MapIndex(nil) = %d, want -1", got)
	}
	if got := frontmatter.MapGet(nil, "a"); got != nil {
		t.Fatalf("MapGet(nil) = %v, want nil", got)
	}
	frontmatter.MapSet(nil, frontmatter.StringNode("a"), frontmatter.StringNode("1"))

	base, err := frontmatter.ParseMapping("a: 1\nb: 2\n")
	if err != nil {
		t.Fatal(err)
	}
	override, err := frontmatter.ParseMapping("b: 20\nc: 30\n")
	if err != nil {
		t.Fatal(err)
	}
	merged := frontmatter.MergeMappings(base, override)
	dumped, err := frontmatter.DumpYAML(merged)
	if err != nil {
		t.Fatal(err)
	}
	wantYAML := "a: 1\nb: 20\nc: 30\n"
	if dumped != wantYAML {
		t.Fatalf("MergeMappings YAML = %q, want %q", dumped, wantYAML)
	}
	// Mutating merged must not mutate base (CloneNode independence).
	frontmatter.MapSet(merged, frontmatter.StringNode("a"), frontmatter.StringNode("mutated"))
	if got := frontmatter.MapGet(base, "a").Value; got != "1" {
		t.Fatalf("base mutated through merged: %q", got)
	}

	b := frontmatter.NewMapBuilder(nil)
	b.Set(frontmatter.StringNode("x"), frontmatter.StringNode("1"))
	b.Set(frontmatter.StringNode("x"), frontmatter.StringNode("2"))

	if got, err := frontmatter.DumpYAML(nil); err != nil || got != "" {
		t.Fatalf("DumpYAML(nil) = (%q, %v)", got, err)
	}
	aliasNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		frontmatter.StringNode("k"),
		{Kind: yaml.AliasNode, Value: "a"},
	}}
	if _, err := frontmatter.DumpYAML(aliasNode); err == nil || !strings.Contains(err.Error(), "aliases") {
		t.Fatalf("DumpYAML(alias) = %v, want alias error", err)
	}

	if got := frontmatter.ComputeBody("head\n\n", "\n\ntail\n"); got != "head\n\ntail" {
		t.Fatalf("ComputeBody(both) = %q", got)
	}
	if got := frontmatter.ComputeBody("", "tail\n"); got != "tail" {
		t.Fatalf("ComputeBody(empty head) = %q", got)
	}
	if got := frontmatter.ComputeBody("head", "\n"); got != "head" {
		t.Fatalf("ComputeBody(empty tail) = %q", got)
	}

	nullMap, err := frontmatter.ParseMapping("null\n")
	if err != nil || len(nullMap.Content) != 0 {
		t.Fatalf("ParseMapping(null) = (%v, %v)", nullMap, err)
	}
	if _, err := frontmatter.ParseMapping("a: 1\n---\nb: 2\n"); err == nil || !strings.Contains(err.Error(), "single YAML document") {
		t.Fatalf("multi-doc ParseMapping = %v", err)
	}
	if _, err := frontmatter.ParseExtends(nil); err == nil {
		t.Fatal("ParseExtends(nil) should fail")
	}
	mapExt, err := frontmatter.ParseMapping("extends:\n  a: 1\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := frontmatter.ParseExtends(frontmatter.MapGet(mapExt, "extends")); err == nil {
		t.Fatal("ParseExtends(mapping) should fail")
	}
	badList, err := frontmatter.ParseMapping("extends: [_ok, 123]\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := frontmatter.ParseExtends(frontmatter.MapGet(badList, "extends")); err == nil {
		t.Fatal("ParseExtends(non-string item) should fail")
	}

	var inherited error = &frontmatter.InheritedPartialError{Message: "bad partial"}
	if inherited.Error() != "bad partial" {
		t.Fatalf("InheritedPartialError.Error() = %q", inherited.Error())
	}
	if pe, ok := errors.AsType[*frontmatter.ParseError](inherited); !ok || pe.Message != "bad partial" {
		t.Fatalf("InheritedPartialError.Unwrap() did not match *ParseError: %v", pe)
	}
}

func TestParseMappingRejectsOversizedAndKeyCollisions(t *testing.T) {
	t.Parallel()

	oversized := "k: " + strings.Repeat("a", frontmatter.MaxFrontmatterBytes)
	if _, err := frontmatter.ParseMapping(oversized); err == nil || !strings.Contains(err.Error(), "maximum size") {
		t.Fatalf("expected oversized frontmatter error, got %v", err)
	}

	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"bool_vs_string", "true: 1\n\"true\": 2\n", "duplicate"},
		{"bool_case", "true: 1\nTrue: 2\n", "duplicate"},
		{"int_hex", "1: a\n0x1: b\n", "duplicate"},
		{"float_vs_int", "1.0: a\n1: b\n", "duplicate"},
		{"non_scalar_seq_key", "[a, b]: 1\n", "scalars"},
		{"non_scalar_map_key", "{a: 1}: 2\n", "scalars"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := frontmatter.ParseMapping(tc.yaml); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ParseMapping(%q) = %v, want substring %q", tc.yaml, err, tc.want)
			}
		})
	}
}
