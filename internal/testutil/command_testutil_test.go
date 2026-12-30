package testutil_test

import (
	"os"
	"runtime"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestWriteShellScript(t *testing.T) {
	t.Parallel()
	const content = "exit 7\n"
	script := testutil.WriteShellScript(t, content)
	raw, err := os.ReadFile(script)
	if err != nil || string(raw) != content {
		t.Fatalf("read script = %q, %v", raw, err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(script)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("test script permissions %o, want 600", mode)
		}
	}
}
