package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func WriteShellScript(t testing.TB, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "fixture.sh")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write shell script: %v", err)
	}
	return path
}
