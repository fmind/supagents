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
	// ErrUNCPath reports a UNC or Windows device path prefix.
	ErrUNCPath = errors.New("UNC and device paths are not supported")
)

func isPathSep(b byte) bool { return b == '/' || b == '\\' }

// IsUNCOrDevicePath reports whether path starts with a UNC or Windows device prefix
// (//, \\, /\, or \/).
func IsUNCOrDevicePath(path string) bool {
	return len(path) >= 2 && isPathSep(path[0]) && isPathSep(path[1])
}

// JoinRaw joins base and rel with the OS path separator without cleaning ".." segments.
func JoinRaw(base, rel string) string {
	if base == "" {
		return rel
	}
	if rel == "" {
		return base
	}
	last := base[len(base)-1]
	if isPathSep(last) {
		return base + strings.TrimLeft(rel, `/\`)
	}
	return base + string(filepath.Separator) + rel
}

// ExpandUserRaw expands a leading "~", "~/", or (on Windows) "~\" using os.UserHomeDir
// without calling filepath.Clean, preserving raw ".." segments for symlink inspection.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandUserRaw(path string) (string, error) {
	isHomePrefix := strings.HasPrefix(path, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(path, `~\`))
	if path != "~" && !isHomePrefix {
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
	return JoinRaw(home, filepath.FromSlash(path[2:])), nil
}

// ExpandUser expands a leading "~", "~/", or (on Windows) "~\" using os.UserHomeDir.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandUser(path string) (string, error) {
	isHomePrefix := strings.HasPrefix(path, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(path, `~\`))
	if path != "~" && !isHomePrefix {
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
	return filepath.Join(home, filepath.FromSlash(path[2:])), nil
}

// IsControlRune reports whether r is a C0/C1 control, DEL, Unicode line separator,
// or Unicode bidirectional spoofing rune.
func IsControlRune(r rune) bool {
	if r < 0x20 || (r >= 0x7F && r <= 0x9F) || r == '\u2028' || r == '\u2029' {
		return true
	}
	return r == '\u061c' || r == '\u200e' || r == '\u200f' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// HasControlChars reports whether s contains disallowed control, line-separator, or bidi runes.
func HasControlChars(s string) bool {
	for _, r := range s {
		if IsControlRune(r) {
			return true
		}
	}
	return false
}

// EscapeControlRunes escapes ESC as \x1b and other control, line-separator, or bidi
// runes as \uXXXX unless permitted by allow. When maxRunes > 0, at most maxRunes input
// runes are emitted.
func EscapeControlRunes(s string, allow func(rune) bool, maxRunes int) string {
	var b strings.Builder
	b.Grow(len(s))
	count := 0
	for _, r := range s {
		if maxRunes > 0 && count >= maxRunes {
			break
		}
		switch {
		case allow != nil && allow(r):
			b.WriteRune(r)
		case r == 0x1b:
			b.WriteString(`\x1b`)
		case IsControlRune(r):
			_, _ = fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
		count++
	}
	return b.String()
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

// ReadDirInScope lists entries in dir through an os.OpenRoot handle pinned to scopeDir.
func ReadDirInScope(scopeDir, dir string) ([]os.DirEntry, error) {
	scopeRoot, err := OpenScope(scopeDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = scopeRoot.Close() }()
	return scopeRoot.ReadDir(dir)
}

func resolveScopedPath(scopeDir, path string, allowRoot bool) (resolvedScope, rel string, err error) {
	resolvedScope, err = ResolvePath(scopeDir)
	if err != nil {
		return "", "", err
	}
	absScope, err := filepath.Abs(scopeDir)
	if err != nil {
		return "", "", err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	cleanAbsPath := filepath.Clean(absPath)
	if !IsWithin(cleanAbsPath, resolvedScope) && !IsWithin(cleanAbsPath, filepath.Clean(absScope)) {
		return "", "", fmt.Errorf("path resolves outside allowed root: %s", path)
	}
	if allowRoot {
		resolvedTarget, rerr := ResolvePath(cleanAbsPath)
		if rerr != nil {
			return "", "", rerr
		}
		rel, err = filepath.Rel(resolvedScope, resolvedTarget)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", "", fmt.Errorf("path resolves outside allowed root: %s", path)
		}
		return resolvedScope, rel, nil
	}
	rel, err = resolveScopedWriteRel(resolvedScope, cleanAbsPath, path)
	if err != nil {
		return "", "", err
	}
	return resolvedScope, rel, nil
}

const maxSymlinkHops = 40

// IsReparseOrSymlink reports whether mode represents a symlink or Windows reparse point.
func IsReparseOrSymlink(mode os.FileMode) bool {
	return mode&(os.ModeSymlink|os.ModeIrregular) != 0
}

func makeRawAbs(path string) (string, error) {
	abs := filepath.FromSlash(path)
	if filepath.IsAbs(abs) {
		return abs, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if filepath.Separator == '\\' && strings.HasPrefix(abs, `\`) {
		return filepath.VolumeName(wd) + abs, nil
	}
	return wd + string(filepath.Separator) + abs, nil
}

// ResolvePath resolves symlinks and reparse points in path even when the leaf,
// trailing segments, or targets do not yet exist. Components are walked left-to-right
// so ".." is evaluated against the physical directory after preceding symlinks.
// UNC and Windows device paths fail closed before any filesystem stat call.
func ResolvePath(path string) (string, error) {
	if IsUNCOrDevicePath(path) {
		return "", fmt.Errorf("%w: %s", ErrUNCPath, path)
	}
	abs, err := makeRawAbs(path)
	if err != nil {
		return "", err
	}
	if IsUNCOrDevicePath(abs) {
		return "", fmt.Errorf("%w: %s", ErrUNCPath, path)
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
		if !IsReparseOrSymlink(info.Mode()) {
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
		if IsUNCOrDevicePath(target) {
			return "", fmt.Errorf("%w: %s", ErrUNCPath, path)
		}
		target = filepath.FromSlash(target)
		if filepath.IsAbs(target) {
			cur = rootPrefix(target)
		} else if filepath.Separator == '\\' && strings.HasPrefix(target, `\`) {
			cur = rootPrefix(cur)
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
// UNC/device paths fail closed and cross-volume Windows paths return without calling os.Lstat.
func EscapesScope(path, scopeDir string, enforceAlways bool) (bool, error) {
	if IsUNCOrDevicePath(path) {
		return false, fmt.Errorf("%w: %s", ErrUNCPath, path)
	}
	rawAbs, err := makeRawAbs(path)
	if err != nil {
		return false, err
	}
	if IsUNCOrDevicePath(rawAbs) {
		return false, fmt.Errorf("%w: %s", ErrUNCPath, path)
	}
	resolvedScope, err := ResolvePath(scopeDir)
	if err != nil {
		return false, err
	}
	if filepath.Separator == '\\' && !strings.EqualFold(filepath.VolumeName(rawAbs), filepath.VolumeName(resolvedScope)) {
		return enforceAlways, nil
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

// IsSymlink reports whether path itself is a symlink or reparse point (without following it).
func IsSymlink(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return IsReparseOrSymlink(info.Mode()), nil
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

// FindSymlinkUnder returns the first symlink or reparse point traversed along path
// outside base's own ancestors. Raw ".." segments are evaluated after checking
// preceding components so symlink/.. traversals cannot hide the symlink.
func FindSymlinkUnder(path, base string) (string, error) {
	if IsUNCOrDevicePath(path) {
		return "", fmt.Errorf("%w: %s", ErrUNCPath, path)
	}
	allowed, err := baseAncestorSymlinks(base)
	if err != nil {
		return "", err
	}
	absPath, err := makeRawAbs(path)
	if err != nil {
		return "", err
	}
	if IsUNCOrDevicePath(absPath) {
		return "", fmt.Errorf("%w: %s", ErrUNCPath, path)
	}
	cur := rootPrefix(absPath)
	for _, part := range splitAbsParts(absPath) {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		isLink, err := IsSymlink(next)
		if err != nil {
			return "", err
		}
		if isLink {
			if !allowed[next] {
				return next, nil
			}
			resolved, err := ResolvePath(next)
			if err != nil {
				return "", err
			}
			cur = resolved
			continue
		}
		cur = next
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
	if IsReparseOrSymlink(info.Mode()) {
		statInfo, statErr := os.Stat(cur)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("refusing broken symlink in source path: %s", cur)
			}
			return statErr
		}
		if !statInfo.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", cur)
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
	return writeInOpenRoot(resolvedDir, filepath.Base(path), path, content, skipIfUnchanged, checkExisting)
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
	resolvedScope, rel, err := resolveScopedPath(scopeDir, path, false)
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

func rootPrefix(abs string) string {
	vol := filepath.VolumeName(abs)
	return vol + string(filepath.Separator)
}

func splitAbsParts(abs string) []string {
	abs = filepath.FromSlash(abs)
	vol := filepath.VolumeName(abs)
	trimmed := strings.TrimPrefix(abs[len(vol):], string(filepath.Separator))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, string(filepath.Separator))
}
