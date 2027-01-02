package fsutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const maxSymlinkHops = 40

// ErrUNCPath reports a UNC or Windows device path prefix.
var ErrUNCPath = errors.New("UNC and device paths are not supported")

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

func expandUserHome(path, homeDir string, clean bool) (string, error) {
	isHomePrefix := strings.HasPrefix(path, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(path, `~\`))
	if path != "~" && !isHomePrefix {
		if strings.HasPrefix(path, "~") {
			return "", fmt.Errorf("cannot expand user home in %q", path)
		}
		return path, nil
	}
	home := homeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("cannot determine home directory: %w", err)
		}
	}
	if path == "~" {
		return home, nil
	}
	rel := filepath.FromSlash(path[2:])
	if clean {
		return filepath.Join(home, rel), nil
	}
	return JoinRaw(home, rel), nil
}

// ExpandHomeRaw expands a leading "~", "~/", or (on Windows) "~\" using homeDir
// (falling back to os.UserHomeDir when empty) without calling filepath.Clean.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandHomeRaw(path, homeDir string) (string, error) {
	return expandUserHome(path, homeDir, false)
}

// ExpandHome expands a leading "~", "~/", or (on Windows) "~\" using homeDir
// (falling back to os.UserHomeDir when empty).
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandHome(path, homeDir string) (string, error) {
	return expandUserHome(path, homeDir, true)
}

// ExpandUserRaw expands a leading "~", "~/", or (on Windows) "~\" using os.UserHomeDir
// without calling filepath.Clean, preserving raw ".." segments for symlink inspection.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandUserRaw(path string) (string, error) {
	return expandUserHome(path, "", false)
}

// ExpandUser expands a leading "~", "~/", or (on Windows) "~\" using os.UserHomeDir.
// Explicit "~otheruser" prefixes are rejected with an error.
func ExpandUser(path string) (string, error) {
	return expandUserHome(path, "", true)
}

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

// WrapNotDirErr wraps OS not-a-directory errors with ErrNonRegular.
func WrapNotDirErr(err error) error {
	if isNotDirErr(err) {
		return fmt.Errorf("%w (%w)", err, ErrNonRegular)
	}
	return err
}

func expandSymlinkStep(cur, next, origPath string, queue []string) (nextCur string, nextQueue []string, err error) {
	target, err := os.Readlink(next)
	if err != nil {
		return "", nil, err
	}
	if IsUNCOrDevicePath(target) {
		return "", nil, fmt.Errorf("%w: %s", ErrUNCPath, origPath)
	}
	target = filepath.FromSlash(target)
	nextCur = cur
	if filepath.IsAbs(target) {
		nextCur = rootPrefix(target)
	} else if filepath.Separator == '\\' && strings.HasPrefix(target, `\`) {
		nextCur = rootPrefix(cur)
	}
	targetParts := splitAbsParts(target)
	nextQueue = make([]string, 0, len(targetParts)+len(queue))
	nextQueue = append(nextQueue, targetParts...)
	nextQueue = append(nextQueue, queue...)
	return nextCur, nextQueue, nil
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
	curIsNonDir := false
	for len(queue) > 0 {
		part := queue[0]
		queue = queue[1:]
		if part == "" {
			continue
		}
		if curIsNonDir {
			return "", fmt.Errorf("%s is not a directory: %w", cur, ErrNonRegular)
		}
		switch part {
		case ".":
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
			return "", WrapNotDirErr(err)
		}
		if !IsReparseOrSymlink(info.Mode()) {
			cur = next
			curIsNonDir = !info.IsDir()
			continue
		}
		hops++
		if hops > maxSymlinkHops {
			return "", fmt.Errorf("%w: %s", syscall.ELOOP, path)
		}
		cur, queue, err = expandSymlinkStep(cur, next, path, queue)
		if err != nil {
			return "", err
		}
		curIsNonDir = false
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
	if IsWithin(absPath, absScope) || IsWithin(absPath, resolvedScope) {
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
		return false, WrapNotDirErr(err)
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
			return WrapNotDirErr(err)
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
				return fmt.Errorf("refusing broken symlink in source path (%w): %s", ErrSymlink, cur)
			}
			return WrapNotDirErr(statErr)
		}
		if !statInfo.IsDir() {
			return fmt.Errorf("%s exists and is not a directory (%w)", cur, ErrNonRegular)
		}
		return nil
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory (%w)", cur, ErrNonRegular)
	}
	return nil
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
