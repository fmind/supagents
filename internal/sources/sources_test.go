package sources_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/fmind/supagents/v7/internal/frontmatter"
	"github.com/fmind/supagents/v7/internal/fsutil"
	"github.com/fmind/supagents/v7/internal/sources"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var testTargets = map[string]bool{
	"AGY": true, "CLAUDE": true, "CODEX": true, "OPENCODE": true,
}

func TestCollectDiamondAndSlotPreservation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "_common.md", "---\nCLAUDE:\n  APPEND_BODY: Shared.\nCODEX: {}\n---\n{{BODY}}\n\n## Footer\nEnd.\n")
	writeFile(t, dir, "_a.md", "---\nextends: _common\nCLAUDE:\n  maxTurns: 10\nCODEX: false\n---\n## A\n{{BODY}}\n")
	writeFile(t, dir, "_b.md", "---\nextends: _common\nCLAUDE:\n  maxTurns: 25\n---\n## B\n")
	writeFile(t, dir, "leaf.md", "---\nextends: [_a, _b]\nname: leaf\n---\nMain.\n")

	list, partials, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) > 0 {
		t.Fatalf("unexpected errors: err=%v errs=%+v", collectErr, errs)
	}
	if len(partials) != 3 || len(list) != 1 {
		t.Fatalf("got %d partials, %d sources", len(partials), len(list))
	}
	src := list[0]
	if _, ok := src.Targets["CODEX"]; ok {
		t.Fatal("expected CODEX opt-out to persist")
	}
	if strings.Count(src.Body, "## Footer") != 1 {
		t.Fatalf("duplicate footer in body:\n%s", src.Body)
	}
	wantBody := "## A\n## B\n\nMain.\n\n## Footer\nEnd."
	if src.Body != wantBody {
		t.Fatalf("got body %q, want %q", src.Body, wantBody)
	}
	if got := src.Targets["CLAUDE"].AppendBody; got != "Shared." {
		t.Fatalf("got append %q, want Shared.", got)
	}
}

func TestCollectCyclesAndSymlinkPartialRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "_a.md", "---\nextends: _b\n---\n")
	writeFile(t, dir, "_b.md", "---\nextends: _a\n---\n")
	writeFile(t, dir, "leaf.md", "---\nextends: _a\n---\nBody.\n")

	_, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) != 1 || !strings.Contains(errs[0].Message, "cyclic partial inheritance") {
		t.Fatalf("expected single cycle error, got err=%v errs=%+v", collectErr, errs)
	}

	dir2 := t.TempDir()
	realP := writeFile(t, dir2, "outside.md", "---\nCLAUDE: {}\n---\nBody.\n")
	if err := os.Symlink(realP, filepath.Join(dir2, "_link.md")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	_, _, errs2, collectErr2 := sources.Collect(t.Context(), dir2, dir2, true, testTargets, true)
	if collectErr2 != nil || len(errs2) == 0 || !strings.Contains(errs2[0].Message, "symlinked partial") {
		t.Fatalf("expected symlinked partial error, got err=%v errs=%+v", collectErr2, errs2)
	}
}

func TestCollectPartialFailureReportedOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "_bad.md", "---\nUNKNOWN: {}\n---\nBody.\n")
	writeFile(t, dir, "one.md", "---\nextends: _bad\n---\nOne.\n")
	writeFile(t, dir, "two.md", "---\nextends: _bad\n---\nTwo.\n")

	_, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) != 1 {
		t.Fatalf("expected single attributed partial error, got err=%v errs=%+v", collectErr, errs)
	}
	if !strings.HasSuffix(errs[0].Path, "_bad.md") {
		t.Fatalf("expected error attributed to _bad.md, got %+v", errs[0])
	}
}

func TestCollectSlotAmplificationRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "_a.md", "---\nCLAUDE: {}\n---\n{{BODY}}\n")
	writeFile(t, dir, "_b.md", "---\nCLAUDE: {}\n---\n{{BODY}}\n{{BODY}}\n")
	writeFile(t, dir, "leaf.md", "---\nextends: [_a, _b]\n---\nBody.\n")

	_, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) == 0 || !strings.Contains(errs[0].Message, "at most one {{BODY}}") {
		t.Fatalf("expected single {{BODY}} error, got err=%v errs=%+v", collectErr, errs)
	}

	// Each partial has <= 1 {{BODY}} slot individually, but merging amplifies into two slots.
	dirMerged := t.TempDir()
	writeFile(t, dirMerged, "_a.md", "---\nCLAUDE: {}\n---\n{{BO{{BODY}}DY}}\n")
	writeFile(t, dirMerged, "_b.md", "---\nextends: _a\nCLAUDE: {}\n---\nDY}}\n{{BO\n")
	writeFile(t, dirMerged, "leaf.md", "---\nextends: _b\n---\nBody.\n")

	_, _, mergedErrs, mergedCollectErr := sources.Collect(t.Context(), dirMerged, dirMerged, true, testTargets, true)
	if mergedCollectErr != nil || len(mergedErrs) == 0 || !strings.Contains(mergedErrs[0].Message, "merged partial body") {
		t.Fatalf("expected merged partial body slot amplification error, got err=%v errs=%+v", mergedCollectErr, mergedErrs)
	}
}

func TestCollectDuplicateTargetKeyRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "dup.md", "---\nname: dup\nCLAUDE:\n  model: x\nCLAUDE: false\n---\nBody.\n")
	_, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) == 0 || !strings.Contains(errs[0].Message, "duplicate") {
		t.Fatalf("expected duplicate key error, got err=%v errs=%+v", collectErr, errs)
	}
}

func TestCollectSymlinkedWorkspacePartials(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	realRoot := filepath.Join(base, "real")
	srcDir := filepath.Join(realRoot, ".agents", "supagents")
	writeFile(t, srcDir, "_base.md", "---\nCLAUDE:\n  model: inherit\n---\n{{BODY}}\n\n## End\n")
	writeFile(t, srcDir, "leaf.md", "---\nextends: _base\nname: leaf\n---\nMain.\n")

	linkRoot := filepath.Join(base, "link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	linkSrc := filepath.Join(linkRoot, ".agents", "supagents")
	list, partials, errs, collectErr := sources.Collect(t.Context(), linkRoot, linkSrc, false, testTargets, true)
	if collectErr != nil || len(errs) > 0 {
		t.Fatalf("unexpected errors under symlinked workspace: err=%v errs=%+v", collectErr, errs)
	}
	if len(partials) != 1 || len(list) != 1 {
		t.Fatalf("got %d partials, %d sources", len(partials), len(list))
	}
	if !strings.Contains(list[0].Body, "Main.") || !strings.Contains(list[0].Body, "## End") {
		t.Fatalf("unexpected merged body: %q", list[0].Body)
	}
}

func TestCollectNonMappingTargetUsesYAMLTypeNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "bad.md", "---\nname: bad\nAGY: [a]\nCLAUDE: text\nCODEX: 42\nOPENCODE: true\n---\nBody.\n")

	list, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) > 0 || len(list) != 1 {
		t.Fatalf("Collect got (list=%d, err=%v, errs=%+v)", len(list), collectErr, errs)
	}
	joined := strings.Join(list[0].Warnings, "\n")
	for _, want := range []string{"(got sequence)", "(got string)", "(got int)", "(got bool)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}
	for _, py := range []string{"(got list)", "(got str)", "(got dict)", "(got NoneType)"} {
		if strings.Contains(joined, py) {
			t.Errorf("warnings still contain Python type name %q:\n%s", py, joined)
		}
	}
}

func TestCollectNonRegularPartialDiagnostic(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "_dir.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "leaf.md", "---\nextends: _dir\nCLAUDE: {}\n---\nBody.\n")
	_, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
	if collectErr != nil || len(errs) == 0 || !strings.Contains(errs[0].Message, "partial is not a regular file") {
		t.Fatalf("expected non-regular partial diagnostic, got err=%v errs=%+v", collectErr, errs)
	}
}

func TestCollectRejectsUNCOutputDirective(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"//attacker.example/share/agent.md",
		`\\attacker.example\share\agent.md`,
		`\\?\UNC\attacker.example\share\agent.md`,
	} {
		dir := t.TempDir()
		writeFile(t, dir, "agent.md", "---\nname: agent\nCLAUDE:\n  OUTPUT: "+raw+"\n---\nBody.\n")
		list, _, errs, collectErr := sources.Collect(t.Context(), dir, dir, true, testTargets, true)
		if collectErr != nil || len(errs) > 0 || len(list) != 1 || len(list[0].Errors) == 0 || !strings.Contains(list[0].Errors[0], "UNC") {
			t.Fatalf("OUTPUT %q should fail with UNC error, got list=%+v errs=%+v err=%v", raw, list, errs, collectErr)
		}
	}
}

func TestParseExtendsAndInheritedPartialError(t *testing.T) {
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
			got, err := sources.ParseExtends(frontmatter.MapGet(m, "extends"))
			if (err != nil) != tc.err {
				t.Fatalf("ParseExtends err = %v, wantErr=%v", err, tc.err)
			}
			if !slices.Equal(tc.want, got) {
				t.Fatalf("ParseExtends = %v, want %v", got, tc.want)
			}
		})
	}
	if _, err := sources.ParseExtends(nil); err == nil {
		t.Fatal("ParseExtends(nil) should fail")
	}
	mapExt, err := frontmatter.ParseMapping("extends:\n  a: 1\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sources.ParseExtends(frontmatter.MapGet(mapExt, "extends")); err == nil {
		t.Fatal("ParseExtends(mapping) should fail")
	}
	badList, err := frontmatter.ParseMapping("extends: [_ok, 123]\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sources.ParseExtends(frontmatter.MapGet(badList, "extends")); err == nil {
		t.Fatal("ParseExtends(non-string item) should fail")
	}
	var inherited error = &sources.InheritedPartialError{Message: "bad partial"}
	if inherited.Error() != "bad partial" {
		t.Fatalf("InheritedPartialError.Error() = %q", inherited.Error())
	}
	if pe, ok := errors.AsType[*frontmatter.ParseError](inherited); !ok || pe.Message != "bad partial" {
		t.Fatalf("InheritedPartialError.Unwrap() did not match *ParseError: %v", pe)
	}
}

func TestPathErrorAndExplicitSourceDirDiagnostics(t *testing.T) {
	t.Parallel()
	if got := (sources.PathError{Path: "/a/b", Message: "boom"}).Error(); got != "/a/b: boom" {
		t.Fatalf("PathError.Error() with path = %q", got)
	}
	if got := (sources.PathError{Message: "boom"}).Error(); got != "boom" {
		t.Fatalf("PathError.Error() without path = %q", got)
	}

	dir := t.TempDir()
	fileSrc := writeFile(t, dir, "plain.md", "not a dir\n")
	fileList, _, filePathErrs, fileErr := sources.Collect(t.Context(), dir, fileSrc, true, testTargets, true)
	if len(fileList) != 0 || len(filePathErrs) != 0 || !errors.Is(fileErr, fsutil.ErrNonRegular) || !strings.Contains(fileErr.Error(), "not a directory") {
		t.Fatalf("explicit regular file source-dir got (%d, %+v, %v), want ErrNonRegular 'not a directory'", len(fileList), filePathErrs, fileErr)
	}

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	pDir := t.TempDir()
	unreadablePartial := writeFile(t, pDir, "_secret.md", "---\nCLAUDE: {}\n---\nBody.\n")
	if err := os.Chmod(unreadablePartial, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadablePartial, 0o600) })
	_, _, pErrs, pCollectErr := sources.Collect(t.Context(), pDir, pDir, true, testTargets, true)
	if pCollectErr != nil || len(pErrs) != 1 || !errors.Is(pErrs[0], os.ErrPermission) {
		t.Fatalf("unreadable partial got err=%v errs=%+v, want os.ErrPermission", pCollectErr, pErrs)
	}

	lockedParent := filepath.Join(t.TempDir(), "locked")
	if err := os.MkdirAll(lockedParent, 0o700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(lockedParent, "sources")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedParent, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedParent, 0o700) })
	sList, _, sPathErrs, sErr := sources.Collect(t.Context(), lockedParent, nested, true, testTargets, true)
	if len(sList) != 0 || len(sPathErrs) != 0 || !errors.Is(sErr, os.ErrPermission) || strings.Contains(sErr.Error(), "does not exist") {
		t.Fatalf("unreadable explicit source-dir parent got (%d, %+v, %v), want os.ErrPermission without 'does not exist'", len(sList), sPathErrs, sErr)
	}
}
