package cliutil_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/matcra587/slack-cli/internal/cli/cliutil"
)

func TestReadInputBoundaryAndSafeErrors(t *testing.T) {
	data, err := cliutil.ReadInput(strings.NewReader("abcd"), 4, "input")
	if err != nil || string(data) != "abcd" {
		t.Fatal("rejected input exactly at limit")
	}
	if data, err := cliutil.ReadInput(strings.NewReader("abcde"), 4, "input"); err == nil || data != nil {
		t.Fatal("accepted oversized input")
	}
	if _, err := cliutil.ReadInput(iotest.ErrReader(errors.New("sensitive provider detail")), 4, "input"); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("reader error unsafely handled")
	}
	if _, err := cliutil.ReadInputFile(t.TempDir()+"/sensitive", 4, "input"); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("file error unsafely handled")
	}
}

func TestReadInputFileRespectsSelectedLinkAndLimit(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "selected")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{target, link} {
		if raw, err := cliutil.ReadInputFile(path, 5, "input"); err != nil || string(raw) != "12345" {
			t.Fatalf("file at limit rejected: %v", err)
		}
		if raw, err := cliutil.ReadInputFile(path, 4, "input"); raw != nil || err == nil || err.Error() != "input exceeds 4 bytes" {
			t.Fatalf("oversize input returned content or wrong error: %v", err)
		}
	}
}
