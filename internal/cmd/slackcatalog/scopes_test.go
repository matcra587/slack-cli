package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefreshScopesFromOfflineIndex(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source := filepath.Join(dir, "index.md")
	output := filepath.Join(dir, "scopes.txt")
	refresh := func(index string) error {
		t.Helper()
		if err := os.WriteFile(source, []byte(index), 0o600); err != nil {
			t.Fatal(err)
		}
		return refreshScopes(t.Context(), http.DefaultClient, source, output)
	}
	const row = "| [pins:read](https://docs.slack.dev/reference/scopes/pins.read.md) | Read pins |\n"
	const other = "| [bookmarks:read](https://docs.slack.dev/reference/scopes/bookmarks.read.md) | Read bookmarks |\n"
	if err := refresh("# Scopes\n" + row + other); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		"# Scopes", row + row, row + strings.ReplaceAll(other, "bookmarks", "bad$name"),
		row + strings.Replace(other, "bookmarks.read.md", "other.md", 1),
	} {
		if err := refresh(invalid); err == nil {
			t.Errorf("accepted invalid index %q", invalid)
		}
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "bookmarks:read\npins:read\n" {
		t.Fatalf("expected sorted scopes preserved after failure, got %q: %v", got, err)
	}
}
