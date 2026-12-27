//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBinaryGenericAPIDiscoveryAndMutationGuard(t *testing.T) {
	binary := buildSlackBinary(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "missing.toml")
	for _, row := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"api", "methods", "users."}, true},
		{[]string{"api", "describe", "users.info"}, true},
		{[]string{"api", "call", "chat.postMessage", "--field", "channel=C123", "--field", "text=Release checks passed.", "--dry-run"}, true},
		{[]string{"api", "call", "chat.postMessage", "--field", "channel=C123", "--field", "text=Release checks passed."}, false},
	} {
		out, diagnostic, err := runSlackBinary(t, binary, path, server.URL, "", append(row.args, "--output=json")...)
		var frame struct{ OK bool }
		if json.Unmarshal([]byte(out), &frame) != nil || frame.OK != row.ok || (err == nil) != row.ok || diagnostic != "" {
			t.Fatalf("unexpected API result for %v: stdout=%s stderr=%s error=%v", row.args, out, diagnostic, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("API discovery, dry run, or mutation guard contacted Slack")
	}
}

func TestBinaryGenericAPIMutationDoesNotRetry(t *testing.T) {
	binary := buildSlackBinary(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth.test" {
			writeAuthTest(w, "T123")
			return
		}
		requests.Add(1)
		if r.URL.Path != "/api/chat.postMessage" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer xoxb-test" {
			t.Error("generic API request lost its method or workspace authentication")
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		writeJSON(w, `{"ok":false,"error":"ratelimited"}`)
	}))
	defer server.Close()
	out, diagnostic, err := runSlackBinary(t, binary, writePipeConfig(t), server.URL, "",
		"api", "call", "chat.postMessage", "--force", "--field", "channel=C123",
		"--field", "text=Release checks passed.", "--no-throttle", "--output=json")
	var frame struct {
		OK   bool
		Data json.RawMessage
	}
	if json.Unmarshal([]byte(out), &frame) != nil || frame.OK || string(frame.Data) != "null" || exitCode(err) != 3 || diagnostic != "" {
		t.Fatalf("unexpected mutation failure: stdout=%s stderr=%s error=%v", out, diagnostic, err)
	}
	if requests.Load() != 1 || strings.Contains(out+diagnostic, "xoxb-test") {
		t.Fatal("generic mutation retried or exposed credentials")
	}
}

func TestBinaryGenericAPIReadAndRecovery(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, mode := range []string{"json", "compact", "human"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/auth.test" {
					writeAuthTest(w, "T123")
					return
				}
				if r.URL.Path != "/api/users.info" || r.Method != http.MethodGet ||
					r.URL.Query().Get("user") != "U123" || r.Header.Get("Authorization") != "Bearer xoxb-test" {
					t.Error("unexpected generic read request")
				}
				if calls.Add(1) == 1 {
					writeJSON(w, `{"ok":false,"error":"missing_scope","needed":"users:read"}`)
					return
				}
				writeJSON(w, `{"ok":true,"user":{"id":"U123","name":"reviewer"}}`)
			}))
			defer server.Close()
			path := writePipeConfig(t)
			args := []string{"api", "call", "users.info", "--field", "user=U123", "--output=" + mode, "--color=never", "--no-throttle"}
			out, diag, err := runSlackBinary(t, binary, path, server.URL, "", args...)
			if exitCode(err) != 1 || calls.Load() != 1 || !strings.Contains(out+diag, "users:read") {
				t.Fatal("generic read lost the missing scope or retried")
			}
			if (mode == "human" && (out != "" || diag == "")) || (mode != "human" && (out == "" || diag != "")) {
				t.Fatal("generic read failure used the wrong stream")
			}
			out, diag, err = runSlackBinary(t, binary, path, server.URL, "", args...)
			if err != nil || diag != "" || calls.Load() != 2 {
				t.Fatal("generic read failed to recover")
			}
			payload := json.RawMessage(out)
			if mode == "json" {
				var frame struct {
					OK   bool
					Data json.RawMessage
					Meta struct {
						Command string
						Exit    int `json:"exit_code"`
					}
				}
				if json.Unmarshal(payload, &frame) != nil || !frame.OK || frame.Meta.Command != "api.call" || frame.Meta.Exit != 0 {
					t.Fatal("missing success envelope")
				}
				payload = frame.Data
			}
			if mode != "human" {
				var data struct {
					Method   string
					Response json.RawMessage
				}
				if json.Unmarshal(payload, &data) != nil || data.Method != "users.info" {
					t.Fatal("missing native response")
				}
				payload = data.Response
			}
			var response struct {
				OK   bool
				User struct{ ID, Name string }
			}
			if json.Unmarshal(payload, &response) != nil || !response.OK || response.User.ID != "U123" || response.User.Name != "reviewer" {
				t.Fatal("generic read changed the returned user")
			}
		})
	}
}

func TestBinaryGenericHistoryPageCap(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth.test" {
			writeAuthTest(w, "T123")
			return
		}
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/conversations.history" || query.Get("channel") != "C123" {
			t.Error("history target changed")
		}
		switch calls.Add(1) {
		case 1:
			if query.Get("cursor") != "" {
				t.Error("first page used a cursor")
			}
			writeJSON(w, `{"ok":true,"messages":[{"text":"First"}],"has_more":true,"response_metadata":{"next_cursor":"second"}}`)
		case 2:
			if query.Get("cursor") != "second" {
				t.Error("continuation changed")
			}
			writeJSON(w, `{"ok":true,"messages":[{"text":"Second"}],"has_more":true,"response_metadata":{"next_cursor":"third"}}`)
		default:
			t.Error("request exceeded the page cap")
		}
	}))
	defer server.Close()
	out, diag, err := runSlackBinary(t, buildSlackBinary(t), writePipeConfig(t), server.URL, "",
		"api", "call", "conversations.history", "--field", "channel=C123", "--paginate", "--max-pages=2", "--output=json", "--no-throttle")
	var frame struct {
		OK   bool
		Data struct {
			Complete       *bool
			NextCursor     string `json:"next_cursor"`
			CompletedPages int    `json:"completed_pages"`
			Pages          []struct {
				OK       bool
				HasMore  bool `json:"has_more"`
				Messages []struct{ Text string }
			}
		}
	}
	if err != nil || diag != "" || calls.Load() != 2 || json.Unmarshal([]byte(out), &frame) != nil || !frame.OK ||
		frame.Data.Complete == nil || *frame.Data.Complete || frame.Data.NextCursor != "third" ||
		frame.Data.CompletedPages != 2 || len(frame.Data.Pages) != 2 {
		t.Fatal("bounded history lost its continuation or page count")
	}
	for i, page := range frame.Data.Pages {
		if !page.OK || !page.HasMore || len(page.Messages) != 1 || page.Messages[0].Text != []string{"First", "Second"}[i] {
			t.Fatal("history changed native page order or contents")
		}
	}
}
