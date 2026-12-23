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
	"syscall"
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

// ExpandUser expands a leading "~" or "~/" using os.UserHomeDir.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandUser(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		if strings.HasPrefix(path, "~") {
			return "", fmt.Errorf("cannot expand user home in %q", path)
		}
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

// HasControlChars reports whether s contains ASCII C0/C1 controls or Unicode line separators.
func HasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || (r >= 0x7F && r <= 0x9F) || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}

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
	flags := syscall.O_RDONLY | syscall.O_NONBLOCK
	if !followSymlinks {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0) //nolint:gosec // callers confine paths before reading regular files
	if err != nil {
		if !followSymlinks && errors.Is(err, syscall.ELOOP) {
			return "", fmt.Errorf("%w: %s", ErrSymlink, path)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	return readFileChecked(f, path)
}

func readRegularUTF8Root(root *os.Root, rel, displayPath string, followSymlinks bool) (string, error) {
	if !followSymlinks {
		if info, lerr := root.Lstat(rel); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
	}
	flags := syscall.O_RDONLY | syscall.O_NONBLOCK
	if !followSymlinks {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := root.OpenFile(rel, flags, 0)
	if err != nil {
		if !followSymlinks && errors.Is(err, syscall.ELOOP) {
			return "", fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
		return "", err
	}
	defer func() { _ = f.Close() }()
	return readFileChecked(f, displayPath)
}

// ReadRegularUTF8InScope reads path confined to scopeDir using os.OpenRoot when
// scopeDir is non-empty, failing closed if path resolves outside scopeDir.
func ReadRegularUTF8InScope(scopeDir, path string, followSymlinks bool) (string, error) {
	if scopeDir == "" {
		return ReadRegularUTF8(path, followSymlinks)
	}
	resolvedScope, err := ResolvePath(scopeDir)
	if err != nil {
		return "", err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rel, ok := relToScope(filepath.Clean(absPath), resolvedScope, filepath.Clean(absScope))
	if !ok {
		return "", fmt.Errorf("path resolves outside allowed root: %s", path)
	}
	root, err := os.OpenRoot(resolvedScope)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	return readRegularUTF8Root(root, rel, path, followSymlinks)
}

func relToScope(cleanAbsPath, resolvedScope, cleanAbsScope string) (string, bool) {
	if IsWithin(cleanAbsPath, resolvedScope) {
		rel, err := filepath.Rel(resolvedScope, cleanAbsPath)
		return rel, err == nil
	}
	if IsWithin(cleanAbsPath, cleanAbsScope) {
		rel, err := filepath.Rel(cleanAbsScope, cleanAbsPath)
		return rel, err == nil
	}
	return "", false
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
	content, err := readRegularUTF8Root(root, base, path, false)
	if err != nil {
		return err
	}
	if err := check(content); err != nil {
		return err
	}
	return root.Remove(base)
}

const maxSymlinkHops = 40

// ResolvePath resolves symlinks in path even when the leaf, trailing segments,
// or symlink targets do not yet exist. Components are walked left-to-right so
// ".." is evaluated against the physical directory after preceding symlinks.
func ResolvePath(path string) (string, error) {
	abs := path
	if !filepath.IsAbs(abs) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		abs = wd + string(filepath.Separator) + path
	}
	cur := rootPrefix(abs)
	queue := splitAbsParts(abs)
	hops := 0
	for len(queue) > 0 {
		part := queue[0]
		queue = queue[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		info, err := os.Lstat(next)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				cur = next
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}
		hops++
		if hops > maxSymlinkHops {
			return "", fmt.Errorf("%w: %s", syscall.ELOOP, path)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			cur = rootPrefix(target)
		}
		targetParts := splitAbsParts(target)
		nextQueue := make([]string, 0, len(targetParts)+len(queue))
		nextQueue = append(nextQueue, targetParts...)
		nextQueue = append(nextQueue, queue...)
		queue = nextQueue
	}
	return filepath.Clean(cur), nil
}

// IsWithin reports whether path is equal to or nested beneath base after cleaning.
func IsWithin(path, base string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// EscapesScope reports whether path resolves outside scopeDir.
// When enforceAlways is false, only paths lexically inside scopeDir are checked for symlink escapes.
func EscapesScope(path, scopeDir string, enforceAlways bool) (bool, error) {
	resolvedScope, err := ResolvePath(scopeDir)
	if err != nil {
		return false, err
	}
	if enforceAlways {
		resolvedPath, err := ResolvePath(path)
		if err != nil {
			return false, err
		}
		return !IsWithin(resolvedPath, resolvedScope), nil
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return false, err
	}
	if IsWithin(absPath, absScope) {
		resolvedPath, err := ResolvePath(path)
		if err != nil {
			return false, err
		}
		return !IsWithin(resolvedPath, resolvedScope), nil
	}
	return false, nil
}

// IsSymlink reports whether path itself is a symlink (without following it).
func IsSymlink(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}

// baseAncestorSymlinks collects symlink components that are ancestors of base itself
// (such as /var -> /private/var on macOS).
func baseAncestorSymlinks(base string) (map[string]bool, error) {
	absBase, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool)
	parts := splitAbsParts(filepath.Clean(absBase))
	cur := rootPrefix(absBase)
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		isLink, err := IsSymlink(cur)
		if err != nil {
			return nil, err
		}
		if isLink {
			allowed[cur] = true
			resolved, err := ResolvePath(cur)
			if err != nil {
				return nil, err
			}
			cur = resolved
		}
	}
	return allowed, nil
}

// FindSymlinkUnder returns the first symlink traversed along path outside base's own ancestors.
func FindSymlinkUnder(path, base string) (string, error) {
	allowed, err := baseAncestorSymlinks(base)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cur := rootPrefix(absPath)
	for _, part := range splitAbsParts(filepath.Clean(absPath)) {
		cur = filepath.Join(cur, part)
		isLink, err := IsSymlink(cur)
		if err != nil {
			return "", err
		}
		if isLink {
			if !allowed[cur] {
				return cur, nil
			}
			resolved, err := ResolvePath(cur)
			if err != nil {
				return "", err
			}
			cur = resolved
		}
	}
	return "", nil
}

// CheckParentDirs rejects broken symlinks or non-directory ancestors along parent.
func CheckParentDirs(parent string) error {
	abs, err := filepath.Abs(parent)
	if err != nil {
		return err
	}
	cur := filepath.Clean(abs)
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			return checkExistingParent(cur, info)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		next := filepath.Dir(cur)
		if next == cur {
			return nil
		}
		cur = next
	}
}

func checkExistingParent(cur string, info os.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		if _, statErr := os.Stat(cur); statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("refusing broken symlink in source path: %s", cur)
			}
			return statErr
		}
		return nil
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", cur)
	}
	return nil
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

// AtomicWrite writes UTF-8 content to path via same-directory temp file, fsync, and rename.
// Process umask is applied atomically by the kernel via mode 0o666 on O_CREAT.
// When checkExisting is non-nil, it is invoked on the current regular file content before rename.
func AtomicWrite(path, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	if !utf8.ValidString(content) {
		return false, fmt.Errorf("%w: cannot write invalid UTF-8 to %s", ErrInvalidUTF8, path)
	}
	if skipIfUnchanged {
		if existing, err := ReadRegularUTF8(path, false); err == nil && existing == content {
			return false, nil
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o777); err != nil { //nolint:gosec // G301: honor process umask cleanly
		return false, err
	}
	tmpPath, f, err := createTempInDir(dir)
	if err != nil {
		return false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := writeSyncClose(f, content); err != nil {
		return false, err
	}
	if err := checkBeforeRename(checkExisting, func() (string, error) {
		return ReadRegularUTF8(path, false)
	}); err != nil {
		return false, err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return false, err
	}
	committed = true
	return true, nil
}

// AtomicWriteInScope writes UTF-8 content atomically pinned to scopeDir via os.OpenRoot
// when scopeDir is non-empty and path is lexically inside scopeDir (failing closed if
// a parent symlink escapes scopeDir). Explicit out-of-scope targets fall back to AtomicWrite.
func AtomicWriteInScope(scopeDir, path, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	if !utf8.ValidString(content) {
		return false, fmt.Errorf("%w: cannot write invalid UTF-8 to %s", ErrInvalidUTF8, path)
	}
	if scopeDir == "" {
		return AtomicWrite(path, content, skipIfUnchanged, checkExisting)
	}
	resolvedScope, err := ResolvePath(scopeDir)
	if err != nil {
		return false, err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return false, err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	cleanAbsPath := filepath.Clean(absPath)
	if !IsWithin(cleanAbsPath, resolvedScope) && !IsWithin(cleanAbsPath, filepath.Clean(absScope)) {
		return AtomicWrite(path, content, skipIfUnchanged, checkExisting)
	}
	rel, err := resolveScopedWriteRel(resolvedScope, cleanAbsPath, path)
	if err != nil {
		return false, err
	}
	return writeInOpenRoot(resolvedScope, rel, path, content, skipIfUnchanged, checkExisting)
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

func writeInOpenRoot(resolvedScope, rel, displayPath, content string, skipIfUnchanged bool, checkExisting func(content string) error) (bool, error) {
	root, err := os.OpenRoot(resolvedScope)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	if skipIfUnchanged {
		if existing, err := readRegularUTF8Root(root, rel, displayPath, false); err == nil && existing == content {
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
		return readRegularUTF8Root(root, rel, displayPath, false)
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

func createTempInDir(dir string) (string, *os.File, error) {
	var buf [8]byte
	for range 16 {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", nil, err
		}
		name := ".supagents-" + hex.EncodeToString(buf[:]) + ".tmp"
		tmpPath := filepath.Join(dir, name)
		//nolint:gosec // G304,G302: random temp file confined to target directory, mode 0o666 lets the kernel apply process umask atomically
		f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			return tmpPath, f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", nil, err
		}
	}
	return "", nil, errors.New("could not allocate unique temporary file")
}

func rootPrefix(abs string) string {
	vol := filepath.VolumeName(abs)
	return vol + string(filepath.Separator)
}

func splitAbsParts(abs string) []string {
	vol := filepath.VolumeName(abs)
	trimmed := strings.TrimPrefix(abs[len(vol):], string(filepath.Separator))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, string(filepath.Separator))
}
