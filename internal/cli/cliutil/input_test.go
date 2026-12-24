package cliutil_test

import (
	"errors"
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
