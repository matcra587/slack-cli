//go:build !unix

package localfile

import (
	"cmp"
	"os"
	"path/filepath"
)

func openTarget(path string, flags int) (*os.File, error) {
	dir, name := filepath.Split(path)
	root, err := os.OpenRoot(cmp.Or(dir, "."))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.OpenFile(name, flags, 0)
}
