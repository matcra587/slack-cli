package localfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matcra587/slack-cli/internal/localfile"
)

func TestOpenCheckedRejectsChangedTarget(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"size", "identity", "symlink"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "output")
			if err := os.WriteFile(path, []byte("prior"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "size":
				err = os.Truncate(path, 1)
			case "identity", "symlink":
				moved := filepath.Join(dir, "old")
				if err := os.Rename(path, moved); err != nil {
					t.Fatal(err)
				}
				if change == "identity" {
					err = os.WriteFile(path, []byte("other"), 0o600)
				} else if err := os.Symlink(moved, path); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if file, err := localfile.OpenChecked(path, before); err == nil {
				_ = file.Close()
				t.Fatal("opened a changed target")
			}
		})
	}
}
