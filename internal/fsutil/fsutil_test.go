package fsutil_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/fmind/supagents/v3/internal/fsutil"
)

func TestExpandUser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	got, err := fsutil.ExpandUser("~")
	if err != nil || got != home {
		t.Fatalf("ExpandUser(~) = (%q, %v), want (%q, nil)", got, err, home)
	}
	got, err = fsutil.ExpandUser("~/sub/file.md")
	want := filepath.Join(home, "sub", "file.md")
	if err != nil || got != want {
		t.Fatalf("ExpandUser(~/sub/file.md) = (%q, %v), want (%q, nil)", got, err, want)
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
	if err := fsutil.CheckParentDirs(filepath.Join(file, "child")); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected non-dir error, got %v", err)
	}
	broken := filepath.Join(dir, "broken")
	if err := os.Symlink(filepath.Join(dir, "missing"), broken); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.CheckParentDirs(filepath.Join(broken, "child")); err == nil || !strings.Contains(err.Error(), "broken symlink") {
		t.Fatalf("expected broken symlink error, got %v", err)
	}
}

func TestAtomicWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "agent.md")

	changed, err := fsutil.AtomicWrite(target, "hello\n", true)
	if err != nil || !changed {
		t.Fatalf("first write = (%v, %v)", changed, err)
	}
	changed, err = fsutil.AtomicWrite(target, "hello\n", true)
	if err != nil || changed {
		t.Fatalf("unchanged write = (%v, %v), want (false, nil)", changed, err)
	}
	if _, err := fsutil.AtomicWrite(target, string([]byte{0xff}), false); !errors.Is(err, fsutil.ErrInvalidUTF8) {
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

func TestAtomicWriteInScopeAndRemoveCheckedRegular(t *testing.T) {
	t.Parallel()
	scope := t.TempDir()
	target := filepath.Join(scope, ".claude", "agents", "agent.md")

	changed, err := fsutil.AtomicWriteInScope(scope, target, "owned\n", true)
	if err != nil || !changed {
		t.Fatalf("AtomicWriteInScope = (%v, %v)", changed, err)
	}
	if err := fsutil.RemoveCheckedRegular(target, func(content string) error {
		if content != "owned\n" {
			return errors.New("unexpected content")
		}
		return nil
	}); err != nil {
		t.Fatalf("RemoveCheckedRegular failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, stat err=%v", err)
	}
}
