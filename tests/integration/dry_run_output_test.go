//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBinaryDryRunOutput(t *testing.T) {
	binary := buildSlackBinary(t)
	config := writePipeConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("dry run made an HTTP request to %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	for _, tc := range []struct {
		name, action string
		args         []string
	}{
		{"bookmark", "Add a bookmark", []string{"bookmark", "add", "-c", "C1234567890", "--title", "Guide", "--link", "https://example.org"}},
		{"status", "Clear your status", []string{"status", "clear"}},
		{"dnd", "Snooze notifications", []string{"dnd", "snooze", "--minutes", "5"}},
		{"pin", "Pin a message", []string{"pin", "add", "-c", "C1234567890", "-t", "1746284582.123456"}},
		{"reply", "Post a reply", []string{"reply", "-c", "C1234567890", "--parent", "1746284582.123456", "-m", "Thanks"}},
		{"schedule", "Schedule a message", []string{"message", "send", "-c", "C1234567890", "-m", "Reminder", "--schedule", "24h"}},
		{"cancel", "Delete a scheduled message", []string{"message", "scheduled", "delete", "-c", "C1234567890", "--scheduled-id", "Q123"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"human", "json", "compact"} {
				args := append([]string{"--dry-run", "--color=never", "--output=" + mode}, tc.args...)
				out, stderr, err := runSlackBinary(t, binary, config, server.URL, "", args...)
				if err != nil || stderr != "" {
					t.Fatalf("%s preview failed: %v, stderr %q", mode, err, stderr)
				}
				if mode == "human" {
					if !strings.HasPrefix(out, "Dry run · "+tc.action) || !strings.Contains(out, "dry_run=true") {
						t.Errorf("unexpected preview: %q", out)
					}
					if tc.name == "cancel" && strings.Contains(out, "deleted=true") {
						t.Errorf("preview claims deletion: %q", out)
					}
					continue
				}
				var data map[string]any
				if err := json.Unmarshal([]byte(out), &data); err != nil {
					t.Fatal(err)
				}
				if mode == "json" {
					if data["ok"] != true {
						t.Fatalf("expected success envelope: %s", out)
					}
					data, _ = data["data"].(map[string]any)
				}
				if tc.name == "cancel" && data["deleted"] != false {
					t.Errorf("%s cancellation preview must report deleted=false", mode)
				}
				if data["dry_run"] != true {
					t.Errorf("%s missing dry_run=true: %s", mode, out)
				}
			}
		})
	}
}
