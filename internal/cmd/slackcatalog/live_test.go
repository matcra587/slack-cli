//go:build slackdocs

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/matcra587/slack-cli/internal/slackcatalog"
)

func TestPublishedSlackContracts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	client := documentationClient()
	t.Run("scopes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "scopes.txt")
		if err := refreshScopes(ctx, client, "https://docs.slack.dev/reference/scopes.md", path); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		local := slackcatalog.ScopeNames()
		published := strings.Fields(string(raw))
		for _, scope := range published {
			if !slices.Contains(local, scope) {
				t.Errorf("missing scope %s", scope)
			}
		}
		for _, scope := range local {
			if !slices.Contains(published, scope) {
				t.Errorf("unlisted scope %s", scope)
			}
		}
		t.Logf("checked %d scopes", len(published))
	})
	t.Run("methods", func(t *testing.T) {
		index, err := fetch(ctx, client, "https://docs.slack.dev/llms-sitemap.md")
		if err != nil {
			t.Fatal(err)
		}
		methods, err := loadMethods(ctx, client, methodURLs(string(index)), "")
		if err != nil {
			t.Fatal(err)
		}
		// Ignore prose changes and the local SDK inventory when comparing API contracts.
		contract := func(m slackcatalog.Method) string {
			m.SourceHash, m.Description, m.SDKMethods = "", "", nil
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		local := map[string]slackcatalog.Method{}
		for _, m := range slackcatalog.All() {
			if m.Source == "official" {
				local[m.Name] = m
			}
		}
		for _, m := range methods {
			pinned, ok := local[m.Name]
			if !ok {
				t.Errorf("missing published method %s", m.Name)
			} else if contract(m) != contract(pinned) {
				t.Errorf("changed contract for %s", m.Name)
			}
			delete(local, m.Name)
		}
		for name := range local {
			t.Errorf("unlisted method %s", name)
		}
		t.Logf("checked %d methods", len(methods))
	})
}
