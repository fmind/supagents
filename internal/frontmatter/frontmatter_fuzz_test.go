package frontmatter_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v4"

	"github.com/fmind/supagents/v4/internal/frontmatter"
)

func isLowerKey(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for i := range len(s) {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
}

func FuzzFrontmatterSplit(f *testing.F) {
	f.Add(uint8(0), uint8(0), "name: demo", "hello\nworld")
	f.Add(uint8(1), uint8(1), "a: 1\nb: 2", "line1\r\nline2\r\n")
	f.Add(uint8(1), uint8(2), "", "\r\nbody\r")
	f.Add(uint8(0), uint8(0), "x: y", "---\nstill body")

	boms := []string{"", "\ufeff"}
	eols := []string{"\n", "\r\n", "\r"}
	f.Fuzz(func(t *testing.T, bomIdx, eolIdx uint8, fmRaw, body string) {
		bom := boms[int(bomIdx)%len(boms)]
		eol := eols[int(eolIdx)%len(eols)]

		var lines []string
		for line := range strings.SplitSeq(strings.ReplaceAll(strings.ReplaceAll(fmRaw, "\r\n", "\n"), "\r", "\n"), "\n") {
			if strings.TrimRight(line, " \t") == "---" {
				continue
			}
			lines = append(lines, line)
		}
		fm := strings.Join(lines, eol)
		doc := bom + "---" + eol + fm + eol + "---" + eol + body

		gotFM, gotBody, err := frontmatter.Split(doc)
		if err != nil {
			t.Fatalf("valid frontmatter split failed: %v", err)
		}
		if strings.ContainsRune(gotFM, '\r') || strings.ContainsRune(gotBody, '\r') {
			t.Fatalf("CR leaked into split output: fm=%q body=%q", gotFM, gotBody)
		}
		wantFM := strings.Join(lines, "\n")
		if gotFM != wantFM {
			t.Fatalf("frontmatter mismatch: got %q want %q", gotFM, wantFM)
		}
		wantBody := strings.Trim(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n"), "\n")
		if gotBody != wantBody {
			t.Fatalf("unexpected body %q from %q (want %q)", gotBody, body, wantBody)
		}
	})
}

func TestFrontmatterParseRejectsAliasesAndDeepNesting(t *testing.T) {
	t.Parallel()
	for depth := frontmatter.MaxDepth + 1; depth <= frontmatter.MaxDepth+20; depth++ {
		deep := strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth)
		if _, err := frontmatter.ParseMapping("x: " + deep + "\n"); err == nil {
			t.Fatalf("expected depth %d YAML to be rejected", depth)
		}
	}
	if _, err := frontmatter.ParseMapping("a: &x 1\nb: *x\n"); err == nil {
		t.Fatal("expected YAML alias to be rejected")
	}
}

func FuzzFrontmatterCloneAndDumpDeterminism(f *testing.F) {
	f.Add("name", "true", "nested", "item1")
	f.Add("date", "2026-12-25", "tags", "go")
	f.Add("num", "123", "list", "abc")
	f.Add("empty", "", "items", "x")
	f.Add("k", "a: b_c-1", "n", "z9")

	f.Fuzz(func(t *testing.T, key, val, nestedKey, itemVal string) {
		if !isLowerKey(key) || !isLowerKey(nestedKey) || key == "nested_map" {
			return
		}
		if !utf8.ValidString(val) || !utf8.ValidString(itemVal) {
			return
		}
		if strings.ContainsAny(val, "\r\n\x00") || strings.ContainsAny(itemVal, "\r\n\x00") {
			return
		}
		m := frontmatter.NewMapping()
		frontmatter.MapSet(m, frontmatter.StringNode(key), frontmatter.StringNode(val))
		inner := frontmatter.NewMapping()
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{frontmatter.StringNode(itemVal)}}
		frontmatter.MapSet(inner, frontmatter.StringNode(nestedKey), seq)
		frontmatter.MapSet(m, frontmatter.StringNode("nested_map"), inner)

		cloned := frontmatter.CloneNode(m)
		clonedVal := frontmatter.MapGet(cloned, key)
		clonedVal.Value = "mutated-scalar"
		clonedSeq := frontmatter.MapGet(frontmatter.MapGet(cloned, "nested_map"), nestedKey)
		clonedSeq.Content[0].Value = "mutated-item"

		if got := frontmatter.MapGet(m, key); got == nil || got.Value != val {
			t.Fatalf("CloneNode scalar mutation leaked into original: got %v want %q", got, val)
		}
		if got := frontmatter.MapGet(frontmatter.MapGet(m, "nested_map"), nestedKey); got == nil || got.Content[0].Value != itemVal {
			t.Fatalf("CloneNode nested sequence mutation leaked into original: got %v want %q", got, itemVal)
		}

		d1, err1 := frontmatter.DumpYAML(m)
		d2, err2 := frontmatter.DumpYAML(m)
		if err1 != nil || err2 != nil || cmp.Diff(d1, d2) != "" {
			t.Fatalf("DumpYAML not deterministic: err=(%v,%v)", err1, err2)
		}
		parsed, err := frontmatter.ParseMapping(d1)
		if err != nil {
			t.Fatalf("ParseMapping(DumpYAML) failed: %v\nyaml:\n%s", err, d1)
		}
		roundTrip := frontmatter.MapGet(parsed, key)
		if roundTrip == nil || roundTrip.Tag != "!!str" || roundTrip.Value != val {
			t.Fatalf("round-trip mismatch for %q: got %+v (yaml:\n%s)", val, roundTrip, d1)
		}
	})
}
