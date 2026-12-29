package sources_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fmind/supagents/v5/internal/fsutil"
	"github.com/fmind/supagents/v5/internal/sources"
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

	list, partials, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %+v", errs)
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

	_, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "cyclic partial inheritance") {
		t.Fatalf("expected single cycle error, got %+v", errs)
	}

	dir2 := t.TempDir()
	realP := writeFile(t, dir2, "outside.md", "---\nCLAUDE: {}\n---\nBody.\n")
	if err := os.Symlink(realP, filepath.Join(dir2, "_link.md")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	_, _, errs2 := sources.Collect(dir2, dir2, true, testTargets, true)
	if len(errs2) == 0 || !strings.Contains(errs2[0].Message, "symlinked partial") {
		t.Fatalf("expected symlinked partial error, got %+v", errs2)
	}
}

func TestCollectPartialFailureReportedOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "_bad.md", "---\nUNKNOWN: {}\n---\nBody.\n")
	writeFile(t, dir, "one.md", "---\nextends: _bad\n---\nOne.\n")
	writeFile(t, dir, "two.md", "---\nextends: _bad\n---\nTwo.\n")

	_, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) != 1 {
		t.Fatalf("expected single attributed partial error, got %+v", errs)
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

	_, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "at most one {{BODY}}") {
		t.Fatalf("expected single {{BODY}} error, got %+v", errs)
	}

	// Each partial has <= 1 {{BODY}} slot individually, but merging amplifies into two slots.
	dirMerged := t.TempDir()
	writeFile(t, dirMerged, "_a.md", "---\nCLAUDE: {}\n---\n{{BO{{BODY}}DY}}\n")
	writeFile(t, dirMerged, "_b.md", "---\nextends: _a\nCLAUDE: {}\n---\nDY}}\n{{BO\n")
	writeFile(t, dirMerged, "leaf.md", "---\nextends: _b\n---\nBody.\n")

	_, _, mergedErrs := sources.Collect(dirMerged, dirMerged, true, testTargets, true)
	if len(mergedErrs) == 0 || !strings.Contains(mergedErrs[0].Message, "merged partial body") {
		t.Fatalf("expected merged partial body slot amplification error, got %+v", mergedErrs)
	}
}

func TestCollectDuplicateTargetKeyRejected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "dup.md", "---\nname: dup\nCLAUDE:\n  model: x\nCLAUDE: false\n---\nBody.\n")
	_, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "duplicate") {
		t.Fatalf("expected duplicate key error, got %+v", errs)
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
	list, partials, errs := sources.Collect(linkRoot, linkSrc, false, testTargets, true)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors under symlinked workspace: %+v", errs)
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

	list, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) > 0 || len(list) != 1 {
		t.Fatalf("Collect got (list=%d, errs=%+v)", len(list), errs)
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
	_, _, errs := sources.Collect(dir, dir, true, testTargets, true)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "partial is not a regular file") {
		t.Fatalf("expected non-regular partial diagnostic, got %+v", errs)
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
		list, _, errs := sources.Collect(dir, dir, true, testTargets, true)
		if len(errs) > 0 || len(list) != 1 || len(list[0].Errors) == 0 || !strings.Contains(list[0].Errors[0], "UNC") {
			t.Fatalf("OUTPUT %q should fail with UNC error, got list=%+v errs=%+v", raw, list, errs)
		}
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
	_, _, fileErrs := sources.Collect(dir, fileSrc, true, testTargets, true)
	if len(fileErrs) != 1 || !errors.Is(fileErrs[0], fsutil.ErrNonRegular) || !strings.Contains(fileErrs[0].Message, "not a directory") {
		t.Fatalf("explicit regular file source-dir got %+v, want ErrNonRegular 'not a directory'", fileErrs)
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
	_, _, pErrs := sources.Collect(pDir, pDir, true, testTargets, true)
	if len(pErrs) != 1 || !errors.Is(pErrs[0], os.ErrPermission) {
		t.Fatalf("unreadable partial got %+v, want os.ErrPermission", pErrs)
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
	_, _, sErrs := sources.Collect(lockedParent, nested, true, testTargets, true)
	if len(sErrs) != 1 || !errors.Is(sErrs[0], os.ErrPermission) || strings.Contains(sErrs[0].Message, "does not exist") {
		t.Fatalf("unreadable explicit source-dir parent got %+v, want os.ErrPermission without 'does not exist'", sErrs)
	}
}
