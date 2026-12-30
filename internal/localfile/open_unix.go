//go:build unix

package localfile

import (
	"os"

	"golang.org/x/sys/unix"
)

// Open just the file. The parent may permit search and writes without
// permitting directory listings. Don't follow a new link or wait on a FIFO
// substituted for the regular file since Lstat.
func openTarget(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
