// Package localfile verifies destinations before atomic replacement.
package localfile

import (
	"errors"
	"os"
	"path/filepath"
)

// WriteTarget follows existing links without replacing them. A new file
// defaults to owner-only access. Previews can skip the write-access probe.
func WriteTarget(path string, probe bool) (string, os.FileMode, error) {
	for range 255 {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return path, 0o600, nil
		}
		if err != nil {
			return "", 0, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return "", 0, err
			}
			if !filepath.IsAbs(target) {
				// Keep ".." until the filesystem has followed preceding links.
				dir, _ := filepath.Split(path)
				target = dir + target
			}
			path = target
			continue
		}
		if !info.Mode().IsRegular() {
			return "", 0, errors.New("destination is not a regular file")
		}
		if probe {
			// Atomic replacement alone would bypass a read-only file's mode.
			file, err := openChecked(path, info, os.O_WRONLY)
			if err != nil {
				return "", 0, err
			}
			if err := file.Close(); err != nil {
				return "", 0, err
			}
		}
		return path, info.Mode().Perm(), nil
	}
	return "", 0, errors.New("too many destination symlinks")
}

// OpenChecked opens an existing regular file for reading if its identity
// and size still match the caller's preflight check.
func OpenChecked(path string, expected os.FileInfo) (*os.File, error) {
	return openChecked(path, expected, os.O_RDONLY)
}

func openChecked(path string, expected os.FileInfo, flags int) (*os.File, error) {
	file, err := openTarget(path, flags)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || !os.SameFile(expected, info) || info.Size() != expected.Size()) {
		err = errors.New("destination changed during file check")
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
