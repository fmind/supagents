// Package fsutil provides confined filesystem operations, control-character checks,
// home expansion, and atomic file writes.
package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	// MaxFileBytes bounds regular file reads to avoid unbounded memory amplification.
	MaxFileBytes = 10 << 20
)

var (
	// ErrNonRegular reports a path that exists but is not a regular file.
	ErrNonRegular = errors.New("not a regular file")
	// ErrSymlink reports a symlink where a regular file or non-symlink directory is required.
	ErrSymlink = errors.New("refusing symlink")
	// ErrInvalidUTF8 reports bytes that are not valid UTF-8.
	ErrInvalidUTF8 = errors.New("not valid UTF-8")
	// ErrFileTooLarge reports a regular file exceeding MaxFileBytes.
	ErrFileTooLarge = errors.New("file exceeds maximum size")
)

func readFileChecked(f *os.File, path string) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s", ErrNonRegular, path)
	}
	if info.Size() > MaxFileBytes {
		return "", fmt.Errorf("%w: %s", ErrFileTooLarge, path)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(data)) > MaxFileBytes {
		return "", fmt.Errorf("%w: %s", ErrFileTooLarge, path)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%w: %s", ErrInvalidUTF8, path)
	}
	return string(data), nil
}

// ReadRegularUTF8 opens path without blocking, rejects non-regular files (and symlinks
// when followSymlinks is false), enforces MaxFileBytes, and validates UTF-8 decoding.
func ReadRegularUTF8(path string, followSymlinks bool) (string, error) {
	f, err := openRegularRead(path, followSymlinks)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return readFileChecked(f, path)
}

func readRegularUTF8Root(root *os.Root, rel, displayPath string) (string, error) {
	f, err := openRegularReadRoot(root, rel, displayPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return readFileChecked(f, displayPath)
}

// ScopeRoot pins an os.OpenRoot handle to a resolved confinement directory so
// callers can inspect directories and read regular files without reopening the root.
type ScopeRoot struct {
	resolvedScope string
	cleanAbsScope string
	root          *os.Root
}

// OpenScope resolves scopeDir once and opens a confined os.OpenRoot handle.
func OpenScope(scopeDir string) (*ScopeRoot, error) {
	resolvedScope, err := ResolvePath(scopeDir)
	if err != nil {
		return nil, err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(resolvedScope)
	if err != nil {
		return nil, err
	}
	return &ScopeRoot{
		resolvedScope: resolvedScope,
		cleanAbsScope: filepath.Clean(absScope),
		root:          root,
	}, nil
}

// Close releases the underlying os.OpenRoot handle.
func (s *ScopeRoot) Close() error {
	return s.root.Close()
}

// ReadRegularUTF8 reads a non-symlink regular UTF-8 file confined to s.
func (s *ScopeRoot) ReadRegularUTF8(path string) (string, error) {
	rel, err := s.relPath(path, false)
	if err != nil {
		return "", err
	}
	return readRegularUTF8Root(s.root, rel, path)
}

// ReadDir lists entries in dir confined to s.
func (s *ScopeRoot) ReadDir(dir string) ([]os.DirEntry, error) {
	rel, err := s.relPath(dir, true)
	if err != nil {
		return nil, err
	}
	f, err := s.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.ReadDir(-1)
}

func (s *ScopeRoot) relPath(path string, allowRoot bool) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cleanAbsPath := filepath.Clean(absPath)
	if !IsWithin(cleanAbsPath, s.resolvedScope) && !IsWithin(cleanAbsPath, s.cleanAbsScope) {
		return "", fmt.Errorf("path resolves outside allowed root: %s", path)
	}
	if allowRoot {
		resolvedTarget, rerr := ResolvePath(cleanAbsPath)
		if rerr != nil {
			return "", rerr
		}
		rel, err := filepath.Rel(s.resolvedScope, resolvedTarget)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("path resolves outside allowed root: %s", path)
		}
		return rel, nil
	}
	if cleanAbsPath == s.resolvedScope || cleanAbsPath == s.cleanAbsScope {
		return "", fmt.Errorf("%w: %s", ErrNonRegular, path)
	}
	return resolveScopedWriteRel(s.resolvedScope, cleanAbsPath, path)
}

// ReadRegularUTF8InScope reads a non-symlink regular UTF-8 file confined to scopeDir
// using os.OpenRoot when scopeDir is non-empty, failing closed if path resolves outside scopeDir.
func ReadRegularUTF8InScope(scopeDir, path string) (string, error) {
	if scopeDir == "" {
		return ReadRegularUTF8(path, false)
	}
	scopeRoot, err := OpenScope(scopeDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = scopeRoot.Close() }()
	return scopeRoot.ReadRegularUTF8(path)
}

// RemoveCheckedRegular verifies path is a regular UTF-8 file passing check and
// removes it through the same os.OpenRoot directory handle.
func RemoveCheckedRegular(path string, check func(content string) error) error {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	content, err := readRegularUTF8Root(root, base, path)
	if err != nil {
		return err
	}
	if err := check(content); err != nil {
		return err
	}
	return root.Remove(base)
}

// RemoveCheckedRegularInScope verifies path is a regular UTF-8 file passing check
// and removes it through an os.OpenRoot handle pinned to scopeDir.
func RemoveCheckedRegularInScope(scopeDir, path string, check func(content string) error) error {
	if scopeDir == "" {
		return RemoveCheckedRegular(path, check)
	}
	scopeRoot, err := OpenScope(scopeDir)
	if err != nil {
		return err
	}
	defer func() { _ = scopeRoot.Close() }()
	rel, err := scopeRoot.relPath(path, false)
	if err != nil {
		return err
	}
	content, err := readRegularUTF8Root(scopeRoot.root, rel, path)
	if err != nil {
		return err
	}
	if err := check(content); err != nil {
		return err
	}
	return scopeRoot.root.Remove(rel)
}

func checkBeforeRename(checkExisting func(content string) error, read func() (string, error)) error {
	if checkExisting == nil {
		return nil
	}
	existing, err := read()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return checkExisting(existing)
}

func writeSyncClose(f *os.File, content string) error {
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// AtomicWrite writes UTF-8 content to path through os.OpenRoot on its parent directory
// via a same-directory temp file, fsync, and atomic rename honoring the process umask.
// When checkExisting is non-nil, it is invoked on the current regular file content before rename.
func AtomicWrite(path, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	if !utf8.ValidString(content) {
		return false, fmt.Errorf("%w: cannot write invalid UTF-8 to %s", ErrInvalidUTF8, path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o777); err != nil { //nolint:gosec // G301: honor process umask cleanly
		return false, err
	}
	resolvedDir, err := ResolvePath(dir)
	if err != nil {
		return false, err
	}
	root, err := os.OpenRoot(resolvedDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	return writeInRoot(root, filepath.Base(path), path, content, skipIfUnchanged, checkExisting)
}

// AtomicWriteInScope writes UTF-8 content atomically pinned to scopeDir via os.OpenRoot.
// When scopeDir is non-empty, paths resolving outside scopeDir fail closed.
func AtomicWriteInScope(scopeDir, path, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	if !utf8.ValidString(content) {
		return false, fmt.Errorf("%w: cannot write invalid UTF-8 to %s", ErrInvalidUTF8, path)
	}
	if scopeDir == "" {
		return AtomicWrite(path, content, skipIfUnchanged, checkExisting)
	}
	scopeRoot, err := OpenScope(scopeDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = scopeRoot.Close() }()
	rel, err := scopeRoot.relPath(path, false)
	if err != nil {
		return false, err
	}
	return writeInRoot(scopeRoot.root, rel, path, content, skipIfUnchanged, checkExisting)
}

func resolveScopedWriteRel(resolvedScope, cleanAbsPath, displayPath string) (string, error) {
	resolvedDir, err := ResolvePath(filepath.Dir(cleanAbsPath))
	if err != nil {
		return "", err
	}
	resolvedTarget := filepath.Join(resolvedDir, filepath.Base(cleanAbsPath))
	rel, err := filepath.Rel(resolvedScope, resolvedTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path resolves outside allowed root: %s", displayPath)
	}
	return rel, nil
}

func writeInRoot(root *os.Root, rel, displayPath, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	if skipIfUnchanged {
		if existing, err := readRegularUTF8Root(root, rel, displayPath); err == nil && existing == content {
			return false, nil
		}
	}
	relDir := filepath.Dir(rel)
	if relDir != "." {
		if err := root.MkdirAll(relDir, 0o777); err != nil {
			return false, err
		}
	}
	tmpRel, f, err := createTempInRoot(root, relDir)
	if err != nil {
		return false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = root.Remove(tmpRel)
		}
	}()
	if err := writeSyncClose(f, content); err != nil {
		return false, err
	}
	if err := checkBeforeRename(checkExisting, func() (string, error) {
		return readRegularUTF8Root(root, rel, displayPath)
	}); err != nil {
		return false, err
	}
	if err := root.Rename(tmpRel, rel); err != nil {
		return false, err
	}
	committed = true
	return true, nil
}

func createTempInRoot(root *os.Root, relDir string) (string, *os.File, error) {
	var buf [8]byte
	for range 16 {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", nil, err
		}
		name := ".supagents-" + hex.EncodeToString(buf[:]) + ".tmp"
		tmpRel := name
		if relDir != "." {
			tmpRel = filepath.Join(relDir, name)
		}
		f, err := root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			return tmpRel, f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", nil, err
		}
	}
	return "", nil, errors.New("could not allocate unique temporary file")
}
