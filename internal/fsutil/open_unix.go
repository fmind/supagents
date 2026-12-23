//go:build !windows

package fsutil

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func openRegularRead(path string, followSymlinks bool) (*os.File, error) {
	flags := syscall.O_RDONLY | syscall.O_NONBLOCK
	if !followSymlinks {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := os.OpenFile(path, flags, 0) //nolint:gosec // callers confine paths before reading regular files
	if err != nil {
		if !followSymlinks && errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, path)
		}
		return nil, err
	}
	return f, nil
}

func openRegularReadRoot(root *os.Root, rel, displayPath string, followSymlinks bool) (*os.File, error) {
	if !followSymlinks {
		if info, lerr := root.Lstat(rel); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
	}
	flags := syscall.O_RDONLY | syscall.O_NONBLOCK
	if !followSymlinks {
		flags |= syscall.O_NOFOLLOW
	}
	f, err := root.OpenFile(rel, flags, 0)
	if err != nil {
		if !followSymlinks && errors.Is(err, syscall.ELOOP) {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
		return nil, err
	}
	return f, nil
}
