package fsutil_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fmind/supagents/v7/internal/fsutil"
)

func TestExpandUser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	got, err := fsutil.ExpandUser("~")
	if err != nil || got != home {
		t.Fatalf("ExpandUser(~) = (%q, %v), want (%q, nil)", got, err, home)
	}
	got, err = fsutil.ExpandUser("~/sub/file.md")
	want := filepath.Join(home, "sub", "file.md")
	if err != nil || got != want {
		t.Fatalf("ExpandUser(~/sub/file.md) = (%q, %v), want (%q, nil)", got, err, want)
	}
	if runtime.GOOS == "windows" {
		gotWin, errWin := fsutil.ExpandUser(`~\sub\file.md`)
		if errWin != nil || gotWin != want {
			t.Fatalf(`ExpandUser(~\sub\file.md) = (%q, %v), want (%q, nil)`, gotWin, errWin, want)
		}
	}
	if _, err := fsutil.ExpandUser("~supagents-nonexistent-user/a"); err == nil {
		t.Fatal("expected error for ~otheruser")
	}
	got, err = fsutil.ExpandUser("/abs/path")
	if err != nil || got != "/abs/path" {
		t.Fatalf("ExpandUser(/abs/path) = (%q, %v), want (/abs/path, nil)", got, err)
	}
}

func TestHasControlChars(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want bool
	}{
		{"plain/path.md", false},
		{"café/über.md", false},
		{"a\nb", true},
		{"a\x00b", true},
		{"a\x7fb", true},
		{"a\u0085b", true},
		{"a\u2028b", true},
		{"a\u2029b", true},
		{"a\u061cb", true},
		{"a\u200eb", true},
		{"a\u200fb", true},
		{"a\u202ab", true},
		{"a\u202eb", true},
		{"a\u2066b", true},
		{"a\u2069b", true},
	}
	for _, tc := range cases {
		if got := fsutil.HasControlChars(tc.in); got != tc.want {
			t.Errorf("HasControlChars(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestReadRegularUTF8(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	reg := filepath.Join(dir, "ok.md")
	if err := os.WriteFile(reg, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := fsutil.ReadRegularUTF8(reg, false)
	if err != nil || got != "hello" {
		t.Fatalf("ReadRegularUTF8(reg) = (%q, %v)", got, err)
	}

	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(reg, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8(link, false); !errors.Is(err, fsutil.ErrSymlink) {
		t.Fatalf("got err %v, want ErrSymlink", err)
	}
	if got, err := fsutil.ReadRegularUTF8(link, true); err != nil || got != "hello" {
		t.Fatalf("follow symlink = (%q, %v)", got, err)
	}

	bad := filepath.Join(dir, "bad.md")
	if err := os.WriteFile(bad, []byte{0xff, 0xfe}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8(bad, false); !errors.Is(err, fsutil.ErrInvalidUTF8) {
		t.Fatalf("got err %v, want ErrInvalidUTF8", err)
	}

	sub := filepath.Join(dir, "subdir")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8(sub, false); !errors.Is(err, fsutil.ErrNonRegular) {
		t.Fatalf("got err %v, want ErrNonRegular", err)
	}
}

func TestEscapesScopeAndFindSymlinkUnder(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	scope := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(scope, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(scope, ".claude", "agents")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatal(err)
	}
	escaped, err := fsutil.EscapesScope(filepath.Join(linkDir, "a.md"), scope, false)
	if err != nil || !escaped {
		t.Fatalf("EscapesScope = (%v, %v), want (true, nil)", escaped, err)
	}
	link, err := fsutil.FindSymlinkUnder(filepath.Join(linkDir, "a.md"), scope)
	if err != nil || link == "" {
		t.Fatalf("FindSymlinkUnder = (%q, %v), want symlink path", link, err)
	}
	clean, err := fsutil.FindSymlinkUnder(filepath.Join(scope, ".agents", "agents", "a.md"), scope)
	if err != nil || clean != "" {
		t.Fatalf("FindSymlinkUnder(clean) = (%q, %v), want empty", clean, err)
	}
}

func TestCheckParentDirs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.CheckParentDirs(filepath.Join(file, "child")); err == nil || !strings.Contains(err.Error(), "not a directory") || !errors.Is(err, fsutil.ErrNonRegular) {
		t.Fatalf("expected non-dir ErrNonRegular error, got %v", err)
	}
	broken := filepath.Join(dir, "broken")
	if err := os.Symlink(filepath.Join(dir, "missing"), broken); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := fsutil.CheckParentDirs(filepath.Join(broken, "child")); err == nil || !strings.Contains(err.Error(), "broken symlink") || !errors.Is(err, fsutil.ErrSymlink) {
		t.Fatalf("expected broken symlink ErrSymlink error, got %v", err)
	}
}

func TestAtomicWriteInScopeBasicsAndFailClosed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "agent.md")

	if _, err := fsutil.AtomicWriteInScope("", target, "hello\n", false, nil); err == nil {
		t.Fatal("AtomicWriteInScope with empty scopeDir must fail closed")
	}
	if _, err := fsutil.ReadRegularUTF8InScope("", target); err == nil {
		t.Fatal("ReadRegularUTF8InScope with empty scopeDir must fail closed")
	}

	changed, err := fsutil.AtomicWriteInScope(dir, target, "hello\n", true, nil)
	if err != nil || !changed {
		t.Fatalf("first write = (%v, %v)", changed, err)
	}
	changed, err = fsutil.AtomicWriteInScope(dir, target, "hello\n", true, nil)
	if err != nil || changed {
		t.Fatalf("unchanged write = (%v, %v), want (false, nil)", changed, err)
	}
	if _, err := fsutil.AtomicWriteInScope(dir, target, string([]byte{0xff}), false, nil); !errors.Is(err, fsutil.ErrInvalidUTF8) {
		t.Fatalf("invalid utf8 err = %v, want ErrInvalidUTF8", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "hello\n" {
		t.Fatalf("existing content corrupted: (%q, %v)", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(entries) != 1 {
		t.Fatalf("leftover temp files: %v (err=%v)", entries, err)
	}

	// checkExisting == nil still rejects overwriting a directory or symlink.
	subDir := filepath.Join(dir, "nested", "as-dir.md")
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.AtomicWriteInScope(dir, subDir, "overwrite\n", false, nil); !errors.Is(err, fsutil.ErrNonRegular) {
		t.Fatalf("AtomicWriteInScope over dir = %v, want ErrNonRegular", err)
	}
	if runtime.GOOS != "windows" {
		sym := filepath.Join(dir, "nested", "sym.md")
		if err := os.Symlink(target, sym); err != nil {
			t.Fatal(err)
		}
		if _, err := fsutil.AtomicWriteInScope(dir, sym, "overwrite\n", false, nil); !errors.Is(err, fsutil.ErrSymlink) {
			t.Fatalf("AtomicWriteInScope over symlink = %v, want ErrSymlink", err)
		}
	}
}

func TestReadRegularUTF8FileTooLarge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	big := filepath.Join(dir, "big.md")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(fsutil.MaxFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8(big, false); !errors.Is(err, fsutil.ErrFileTooLarge) {
		t.Fatalf("got err %v, want ErrFileTooLarge", err)
	}
}

func TestAtomicWriteInScopeAndRemoveCheckedRegularInScope(t *testing.T) {
	t.Parallel()
	scope := t.TempDir()
	target := filepath.Join(scope, ".claude", "agents", "agent.md")

	changed, err := fsutil.AtomicWriteInScope(scope, target, "owned\n", true, nil)
	if err != nil || !changed {
		t.Fatalf("AtomicWriteInScope = (%v, %v)", changed, err)
	}
	if err := fsutil.RemoveCheckedRegularInScope("", target, func(string) error { return nil }); err == nil {
		t.Fatal("RemoveCheckedRegularInScope with empty scopeDir must fail closed")
	}
	if err := fsutil.RemoveCheckedRegularInScope(scope, target, func(content string) error {
		if content != "owned\n" {
			return errors.New("unexpected content")
		}
		return nil
	}); err != nil {
		t.Fatalf("RemoveCheckedRegularInScope failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, stat err=%v", err)
	}
}

func TestResolvePathDanglingSymlink(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	scope := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(scope, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	resolvedOutside, err := fsutil.ResolvePath(outside)
	if err != nil {
		t.Fatal(err)
	}

	absLink := filepath.Join(scope, ".claude", "agents")
	if err := os.Symlink(filepath.Join(outside, "nonexistent"), absLink); err != nil {
		t.Fatal(err)
	}
	gotAbs, err := fsutil.ResolvePath(filepath.Join(absLink, "a.md"))
	wantAbs := filepath.Join(resolvedOutside, "nonexistent", "a.md")
	if err != nil || gotAbs != wantAbs {
		t.Fatalf("ResolvePath(abs dangling) = (%q, %v), want (%q, nil)", gotAbs, err, wantAbs)
	}
	escaped, err := fsutil.EscapesScope(filepath.Join(absLink, "a.md"), scope, false)
	if err != nil || !escaped {
		t.Fatalf("EscapesScope(abs dangling) = (%v, %v), want (true, nil)", escaped, err)
	}

	relLink := filepath.Join(scope, ".claude", "rel-agents")
	if err := os.Symlink(filepath.Join("..", "..", "outside", "nonexistent"), relLink); err != nil {
		t.Fatal(err)
	}
	gotRel, err := fsutil.ResolvePath(filepath.Join(relLink, "a.md"))
	if err != nil || gotRel != wantAbs {
		t.Fatalf("ResolvePath(rel dangling) = (%q, %v), want (%q, nil)", gotRel, err, wantAbs)
	}
	escapedRel, err := fsutil.EscapesScope(filepath.Join(relLink, "a.md"), scope, false)
	if err != nil || !escapedRel {
		t.Fatalf("EscapesScope(rel dangling) = (%v, %v), want (true, nil)", escapedRel, err)
	}

	loopA := filepath.Join(scope, "loop-a")
	loopB := filepath.Join(scope, "loop-b")
	if err := os.Symlink(loopB, loopA); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loopA, loopB); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ResolvePath(filepath.Join(loopA, "a.md")); err == nil {
		t.Fatal("expected symlink loop error")
	}

	// Trace A: relative dangling symlink under a symlinked parent dir.
	outsideDangling := filepath.Join(outside, "dangling-rel")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "secret", "missing"), outsideDangling); err != nil {
		t.Fatal(err)
	}
	subLink := filepath.Join(scope, "sub-to-outside")
	if err := os.Symlink(outside, subLink); err != nil {
		t.Fatal(err)
	}
	resolvedBase, err := fsutil.ResolvePath(base)
	if err != nil {
		t.Fatal(err)
	}
	wantSecret := filepath.Join(resolvedBase, "secret", "missing", "a.md")
	gotTraceA, err := fsutil.ResolvePath(filepath.Join(subLink, "dangling-rel", "a.md"))
	if err != nil || gotTraceA != wantSecret {
		t.Fatalf("ResolvePath(Trace A) = (%q, %v), want (%q, nil)", gotTraceA, err, wantSecret)
	}
	escapedA, err := fsutil.EscapesScope(filepath.Join(subLink, "dangling-rel", "a.md"), scope, true)
	if err != nil || !escapedA {
		t.Fatalf("EscapesScope(Trace A) = (%v, %v), want (true, nil)", escapedA, err)
	}

	// Trace B: dangling symlink target containing in_scope_link/../secret/missing.
	fooLink := filepath.Join(scope, "foo")
	if err := os.Symlink(outside, fooLink); err != nil {
		t.Fatal(err)
	}
	traceBLink := filepath.Join(scope, "dangling-foo")
	if err := os.Symlink("foo/../secret/missing", traceBLink); err != nil {
		t.Fatal(err)
	}
	gotTraceB, err := fsutil.ResolvePath(filepath.Join(traceBLink, "a.md"))
	if err != nil || gotTraceB != wantSecret {
		t.Fatalf("ResolvePath(Trace B) = (%q, %v), want (%q, nil)", gotTraceB, err, wantSecret)
	}
	escapedB, err := fsutil.EscapesScope(filepath.Join(traceBLink, "a.md"), scope, true)
	if err != nil || !escapedB {
		t.Fatalf("EscapesScope(Trace B) = (%v, %v), want (true, nil)", escapedB, err)
	}
}

func TestAtomicWriteInScopeSymlinkedWorkspace(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	realScope := filepath.Join(base, "real")
	outside := filepath.Join(base, "outside")
	dotfilesAgents := filepath.Join(realScope, "dotfiles", "agents")
	if err := os.MkdirAll(dotfilesAgents, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	linkScope := filepath.Join(base, "link")
	if err := os.Symlink(realScope, linkScope); err != nil {
		t.Fatal(err)
	}

	direct := filepath.Join(linkScope, ".claude", "agents", "a.md")
	if changed, err := fsutil.AtomicWriteInScope(linkScope, direct, "first\n", true, nil); err != nil || !changed {
		t.Fatalf("write under symlinked scope failed: (%v, %v)", changed, err)
	}

	// Legitimate in-scope absolute symlink directory.
	inScopeLink := filepath.Join(realScope, ".codex", "agents")
	if err := os.MkdirAll(filepath.Dir(inScopeLink), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfilesAgents, inScopeLink); err != nil {
		t.Fatal(err)
	}
	viaAbsLink := filepath.Join(linkScope, ".codex", "agents", "b.md")
	if changed, err := fsutil.AtomicWriteInScope(linkScope, viaAbsLink, "second\n", true, nil); err != nil || !changed {
		t.Fatalf("write via in-scope absolute symlink failed: (%v, %v)", changed, err)
	}

	// Escaping symlink inside symlinked scope must fail closed and never write outside.
	escapeDir := filepath.Join(realScope, ".grok", "agents")
	if err := os.MkdirAll(filepath.Dir(escapeDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, escapeDir); err != nil {
		t.Fatal(err)
	}
	escapeTarget := filepath.Join(linkScope, ".grok", "agents", "evil.md")
	if _, err := fsutil.AtomicWriteInScope(linkScope, escapeTarget, "evil\n", false, nil); err == nil {
		t.Fatal("expected escaping symlink inside symlinked scope to fail closed")
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.md")); !os.IsNotExist(err) {
		t.Fatalf("must not write outside scope, stat err=%v", err)
	}

	// checkExisting callback must block overwriting an unowned file.
	if _, err := fsutil.AtomicWriteInScope(linkScope, direct, "overwrite\n", false, func(existing string) error {
		if existing != "expected-marker" {
			return errors.New("not owned")
		}
		return nil
	}); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Fatalf("expected checkExisting refusal, got %v", err)
	}
	got, err := os.ReadFile(direct)
	if err != nil || string(got) != "first\n" {
		t.Fatalf("file was modified despite checkExisting error: (%q, %v)", got, err)
	}
}

func TestReadRegularUTF8InScopeSymlinkedWorkspace(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	realScope := filepath.Join(base, "real")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(realScope, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	linkScope := filepath.Join(base, "link")
	if err := os.Symlink(realScope, linkScope); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(realScope, "doc.md")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := fsutil.ReadRegularUTF8InScope(linkScope, filepath.Join(linkScope, "doc.md"))
	if err != nil || got != "hello" {
		t.Fatalf("ReadRegularUTF8InScope(linkScope) = (%q, %v)", got, err)
	}
	sym := filepath.Join(realScope, "sym.md")
	if err := os.Symlink(file, sym); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8InScope(linkScope, filepath.Join(linkScope, "sym.md")); !errors.Is(err, fsutil.ErrSymlink) {
		t.Fatalf("expected ErrSymlink, got %v", err)
	}
	outsideFile := filepath.Join(outside, "ext.md")
	if err := os.WriteFile(outsideFile, []byte("ext"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.ReadRegularUTF8InScope(linkScope, outsideFile); err == nil {
		t.Fatal("expected error for path outside allowed root")
	}

	// In-scope absolute symlink directory must succeed for regular files while rejecting leaf symlinks.
	targetDir := filepath.Join(realScope, "dotfiles", "agents")
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	regInTarget := filepath.Join(targetDir, "ok.md")
	if err := os.WriteFile(regInTarget, []byte("via-abs"), 0o600); err != nil {
		t.Fatal(err)
	}
	leafInTarget := filepath.Join(targetDir, "leaf.md")
	if err := os.Symlink(file, leafInTarget); err != nil {
		t.Fatal(err)
	}
	absLinkDir := filepath.Join(realScope, ".codex", "agents")
	if err := os.MkdirAll(filepath.Dir(absLinkDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetDir, absLinkDir); err != nil {
		t.Fatal(err)
	}
	viaGot, err := fsutil.ReadRegularUTF8InScope(linkScope, filepath.Join(linkScope, ".codex", "agents", "ok.md"))
	if err != nil || viaGot != "via-abs" {
		t.Fatalf("ReadRegularUTF8InScope(viaAbsLink regular) = (%q, %v)", viaGot, err)
	}
	if _, err := fsutil.ReadRegularUTF8InScope(linkScope, filepath.Join(linkScope, ".codex", "agents", "leaf.md")); !errors.Is(err, fsutil.ErrSymlink) {
		t.Fatalf("ReadRegularUTF8InScope(viaAbsLink leaf symlink) = %v, want ErrSymlink", err)
	}
}

func TestFindSymlinkUnderWithoutCleaningDotDot(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	scope := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	sub := filepath.Join(scope, ".claude", "agents", "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outside, "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	raw := link + string(filepath.Separator) + ".."
	gotRaw, err := fsutil.FindSymlinkUnder(raw, scope)
	if err != nil || gotRaw == "" {
		t.Fatalf("FindSymlinkUnder(%q) = (%q, %v), want symlink detected", raw, gotRaw, err)
	}
	rawFile := link + string(filepath.Separator) + ".." + string(filepath.Separator) + "agent.md"
	gotFile, err := fsutil.FindSymlinkUnder(rawFile, scope)
	if err != nil || gotFile == "" {
		t.Fatalf("FindSymlinkUnder(%q) = (%q, %v), want symlink detected", rawFile, gotFile, err)
	}
}

func TestAtomicWriteInScopeFailsClosedOutsideScope(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	scope := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(scope, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(outside, "agent.md")
	if _, err := fsutil.AtomicWriteInScope(scope, target, "evil\n", false, nil); err == nil {
		t.Fatal("AtomicWriteInScope must fail closed when target is outside scopeDir")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("outside target was written: stat err=%v", err)
	}
	if _, err := fsutil.AtomicWriteInScope(scope, scope, "evil\n", false, nil); !errors.Is(err, fsutil.ErrNonRegular) {
		t.Fatalf("AtomicWriteInScope(scope, scope) = %v, want ErrNonRegular", err)
	}
}

func TestCheckParentDirsRejectsSymlinkToFile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "regular")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "file-link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.CheckParentDirs(link); err == nil || !strings.Contains(err.Error(), "not a directory") || !errors.Is(err, fsutil.ErrNonRegular) {
		t.Fatalf("CheckParentDirs(symlink-to-file) = %v, want 'not a directory' (ErrNonRegular)", err)
	}
}

func TestScopeRootReadDirAndRemoveCheckedRegularInScope(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	scope := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	inDir := filepath.Join(scope, ".claude", "agents")
	if err := os.MkdirAll(inDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	inFile := filepath.Join(inDir, "a.md")
	if err := os.WriteFile(inFile, []byte("owned\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(outside, "b.md")
	if err := os.WriteFile(outFile, []byte("owned\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sr, err := fsutil.OpenScope(scope)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sr.Close() })
	entries, err := sr.ReadDir(inDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "a.md" {
		t.Fatalf("ScopeRoot.ReadDir(inDir) = (%v, %v)", entries, err)
	}
	if _, err := sr.ReadDir(outside); err == nil {
		t.Fatal("ScopeRoot.ReadDir(outside) must fail closed")
	}
	if _, err := sr.ReadDir(filepath.Join(scope, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ScopeRoot.ReadDir(missing) = %v, want ErrNotExist", err)
	}
	if _, err := sr.ReadDir(inFile); !errors.Is(err, fsutil.ErrNonRegular) || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ScopeRoot.ReadDir(regular file) = %v, want ErrNonRegular (and not ErrNotExist)", err)
	}

	if err := fsutil.RemoveCheckedRegularInScope(scope, outFile, func(string) error { return nil }); err == nil {
		t.Fatal("RemoveCheckedRegularInScope(outside) must fail closed")
	}
	if err := fsutil.RemoveCheckedRegularInScope(scope, inFile, func(c string) error {
		if c != "owned\n" {
			return errors.New("bad")
		}
		return nil
	}); err != nil {
		t.Fatalf("RemoveCheckedRegularInScope(inFile) failed: %v", err)
	}
	if _, err := os.Stat(inFile); !os.IsNotExist(err) {
		t.Fatalf("expected inFile removed, stat err=%v", err)
	}
}

func TestUNCAndDevicePathsFailClosed(t *testing.T) {
	t.Parallel()
	scope := t.TempDir()
	for _, p := range []string{
		"//attacker.example/share/agent.md",
		`\\attacker.example\share\agent.md`,
		`\\?\UNC\attacker.example\share\agent.md`,
		`\\.\pipe\supagents`,
		`/\attacker.example/share`,
		`\/attacker.example\share`,
	} {
		if !fsutil.IsUNCOrDevicePath(p) {
			t.Errorf("IsUNCOrDevicePath(%q) = false, want true", p)
		}
		if _, err := fsutil.ResolvePath(p); !errors.Is(err, fsutil.ErrUNCPath) {
			t.Errorf("ResolvePath(%q) = %v, want ErrUNCPath", p, err)
		}
		if _, err := fsutil.EscapesScope(p, scope, true); !errors.Is(err, fsutil.ErrUNCPath) {
			t.Errorf("EscapesScope(%q) = %v, want ErrUNCPath", p, err)
		}
		if _, err := fsutil.FindSymlinkUnder(p, scope); !errors.Is(err, fsutil.ErrUNCPath) {
			t.Errorf("FindSymlinkUnder(%q) = %v, want ErrUNCPath", p, err)
		}
	}
	for _, ok := range []string{"/tmp/a.md", `C:\tmp\a.md`, "rel/a.md", ""} {
		if fsutil.IsUNCOrDevicePath(ok) {
			t.Errorf("IsUNCOrDevicePath(%q) = true, want false", ok)
		}
	}

	if runtime.GOOS != "windows" {
		link := filepath.Join(scope, "unc-link")
		if err := os.Symlink("//attacker.example/share/agent.md", link); err != nil {
			t.Fatal(err)
		}
		if _, err := fsutil.ResolvePath(link); !errors.Is(err, fsutil.ErrUNCPath) {
			t.Fatalf("ResolvePath(symlink->UNC) = %v, want ErrUNCPath", err)
		}
	}
}

func TestReparseRawExpandAndEscapeHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if fsutil.IsReparseOrSymlink(0) || fsutil.IsReparseOrSymlink(os.ModeDir) {
		t.Fatal("regular file or plain dir must not match IsReparseOrSymlink")
	}
	if !fsutil.IsReparseOrSymlink(os.ModeSymlink) || !fsutil.IsReparseOrSymlink(os.ModeDir|os.ModeIrregular) {
		t.Fatal("symlink and NTFS junction modes must match IsReparseOrSymlink")
	}

	gotJoin := fsutil.JoinRaw(filepath.Join(home, "a"), filepath.FromSlash("link/../b.md"))
	if !strings.Contains(gotJoin, "link"+string(filepath.Separator)+"..") {
		t.Fatalf("JoinRaw cleaned traversal segment: %q", gotJoin)
	}
	gotHome, err := fsutil.ExpandUserRaw("~/.claude/agents/link/../agent.md")
	if err != nil || !strings.Contains(gotHome, "link"+string(filepath.Separator)+"..") {
		t.Fatalf("ExpandUserRaw = (%q, %v), want raw link/.. preserved", gotHome, err)
	}
	if _, err := fsutil.ExpandUserRaw("~supagents-nonexistent-user/a"); err == nil {
		t.Fatal("ExpandUserRaw(~otheruser) must fail")
	}

	escaped := fsutil.EscapeControlRunes("a\tb\nc\x1b[31m\u202e!", func(r rune) bool { return r == '\n' }, 10)
	want := "a\\u0009b\nc\\x1b[31m"
	if escaped != want {
		t.Fatalf("EscapeControlRunes = %q, want %q", escaped, want)
	}
}

func TestResolvePathRejectsRegularFileTraversal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	reg := filepath.Join(dir, "plain-file")
	if err := os.WriteFile(reg, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := fsutil.ResolvePath(reg); err != nil || filepath.Base(got) != "plain-file" {
		t.Fatalf("ResolvePath(regular leaf) = (%q, %v)", got, err)
	}
	for _, bad := range []string{
		reg + string(filepath.Separator) + "child",
		reg + string(filepath.Separator) + ".." + string(filepath.Separator) + "sibling",
		reg + string(filepath.Separator) + ".",
	} {
		if _, err := fsutil.ResolvePath(bad); !errors.Is(err, fsutil.ErrNonRegular) {
			t.Errorf("ResolvePath(%q) = %v, want ErrNonRegular", bad, err)
		}
	}
}

func TestEscapesScopeChecksResolvedScope(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}
	base := t.TempDir()
	realScope := filepath.Join(base, "real")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(realScope, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	linkScope := filepath.Join(base, "link")
	if err := os.Symlink(realScope, linkScope); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(realScope, ".claude", "agents")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatal(err)
	}

	resolvedReal, err := fsutil.ResolvePath(realScope)
	if err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(resolvedReal, ".claude", "agents", "agent.md")
	escaped, err := fsutil.EscapesScope(candidate, linkScope, false)
	if err != nil || !escaped {
		t.Fatalf("EscapesScope(%q, %q, false) = (%v, %v), want (true, nil)", candidate, linkScope, escaped, err)
	}
}
