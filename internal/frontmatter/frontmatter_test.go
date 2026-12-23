package frontmatter_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v3/internal/frontmatter"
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
