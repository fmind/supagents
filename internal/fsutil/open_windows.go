//go:build windows

package fsutil

import (
	"fmt"
	"os"
)

func openRegularRead(path string, followSymlinks bool) (*os.File, error) {
	var linfo os.FileInfo
	if !followSymlinks {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if isReparseOrSymlink(info.Mode()) {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, path)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s", ErrNonRegular, path)
		}
		linfo = info
	}
	f, err := os.Open(path) //nolint:gosec // callers confine paths before reading regular files
	if err != nil {
		return nil, err
	}
	if !followSymlinks && linfo != nil {
		finfo, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if !os.SameFile(linfo, finfo) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s", ErrSymlink, path)
		}
	}
	return f, nil
}

func openRegularReadRoot(root *os.Root, rel, displayPath string, followSymlinks bool) (*os.File, error) {
	var linfo os.FileInfo
	if !followSymlinks {
		info, err := root.Lstat(rel)
		if err != nil {
			return nil, err
		}
		if isReparseOrSymlink(info.Mode()) {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: %s", ErrNonRegular, displayPath)
		}
		linfo = info
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	if !followSymlinks && linfo != nil {
		finfo, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if !os.SameFile(linfo, finfo) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s", ErrSymlink, displayPath)
		}
	}
	return f, nil
}
