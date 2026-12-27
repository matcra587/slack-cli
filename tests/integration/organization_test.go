//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slack-go/slack"
)

func TestBinaryOrganizationFailureRecoveryPreservesConfig(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, row := range []struct {
		name, method, reply string
		args                []string
	}{
		{"dnd", "dnd.setSnooze", `{"ok":true,"snooze_enabled":true,"snooze_remaining":3600}`, []string{"dnd", "snooze", "--minutes=60"}},
		{"pin", "pins.add", `{"ok":true}`, []string{"pin", "add", "--channel=C123", "--timestamp=1746284500.000001"}},
		{"bookmark", "bookmarks.add", `{"ok":true,"bookmark":{"id":"Bk123","channel_id":"C123","title":"Runbook","link":"https://example.com"}}`, []string{"bookmark", "add", "--channel=C123", "--title=Runbook", "--link=https://example.com"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			configPath := writeStatusUserConfig(t)
			before, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			var phase, calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method := strings.TrimPrefix(r.URL.Path, "/api/")
				if r.Method != http.MethodPost || r.URL.RawQuery != "" {
					t.Error("unexpected SDK method or query")
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				if r.PostForm.Get("token") != "xoxb-test" {
					t.Error("synthetic credential not used")
				}
				if method == "auth.test" {
					w.Header().Set("X-OAuth-Scopes", "dnd:write,pins:write,bookmarks:write")
					writeJSON(w, `{"ok":true,"user_id":"U123","team_id":"T123"}`)
					return
				}
				if method != row.method {
					t.Errorf("unexpected API method: %s", method)
					w.WriteHeader(404)
					return
				}
				calls.Add(1)
				if phase.Load() == 0 {
					w.WriteHeader(503)
					writeJSON(w, `{"ok":false,"error":"internal_error"}`)
					return
				}
				writeJSON(w, row.reply)
			}))
			defer server.Close()
			for _, step := range []int32{0, 1} {
				phase.Store(step)
				args := append(row.args, "--output=json", "--no-throttle", "--timeout=2s")
				out, diagnostics, err := runSlackBinary(t, binary, configPath, server.URL, "", args...)
				var frame struct {
					OK   bool `json:"ok"`
					Meta struct {
						Command string `json:"command"`
					} `json:"meta"`
				}
				if json.Unmarshal([]byte(out), &frame) != nil || frame.OK != (step == 1) || frame.Meta.Command != row.args[0]+"."+row.args[1] || diagnostics != "" || (err == nil) != (step == 1) {
					t.Fatalf("unexpected process result: step=%d exit=%d stdout=%s stderr=%s", step, exitCode(err), out, diagnostics)
				}
				if calls.Load() != step+1 || strings.Contains(out, "xoxb-test") {
					t.Fatalf("expected one operation per invocation: step=%d calls=%d", step, calls.Load())
				}
				after, err := os.ReadFile(configPath)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("operation changed saved config")
				}
			}
		})
	}
}

func TestBinaryDNDSnoozePreservesScheduledState(t *testing.T) {
	const now = 1800000000
	scheduled := slack.DNDStatus{Enabled: true, NextStartTimestamp: now + 3600, NextEndTimestamp: now + 7200}
	snoozeState := slack.SnoozeInfo{SnoozeEnabled: true, SnoozeEndTime: now + 60, SnoozeRemaining: 60}
	active := slack.DNDStatus{Enabled: true, NextStartTimestamp: now, NextEndTimestamp: now + 60, SnoozeInfo: snoozeState}
	var snoozed atomic.Bool
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		w.Header().Set("X-OAuth-Scopes", "dnd:read,dnd:write")
		status := scheduled
		if snoozed.Load() {
			status = active
		}
		var data any
		switch r.URL.Path {
		case "/api/auth.test":
			writeAuthTest(w, "T123")
			return
		case "/api/dnd.info":
			if r.Form.Get("user") != "U123" {
				t.Error("incorrect DND user")
			}
			data = struct {
				OK bool `json:"ok"`
				slack.DNDStatus
			}{true, status}
		case "/api/dnd.teamInfo":
			if r.Form.Get("users") != "U123,U456" {
				t.Error("incorrect DND team targets")
			}
			data = map[string]any{"ok": true, "users": map[string]slack.DNDStatus{"U123": status, "U456": {}}}
		case "/api/dnd.setSnooze":
			if r.Form.Get("num_minutes") != "1" || snoozed.Swap(true) {
				t.Error("incorrect or repeated snooze")
			}
			writes.Add(1)
			data = struct {
				OK bool `json:"ok"`
				slack.SnoozeInfo
			}{true, active.SnoozeInfo}
		case "/api/dnd.endSnooze":
			if !snoozed.Swap(false) {
				t.Error("unexpected snooze end")
			}
			writes.Add(1)
			data = map[string]bool{"ok": true, "snooze_enabled": false}
		default:
			t.Errorf("unexpected DND method %s", r.URL.Path)
		}
		if err := json.NewEncoder(w).Encode(data); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	binary, path := buildSlackBinary(t), writeStatusUserConfig(t)
	run := func(action string, flags ...string) map[string]json.RawMessage {
		t.Helper()
		args := append([]string{"dnd", action, "--output=json", "--no-throttle"}, flags...)
		out, diag, err := runSlackBinary(t, binary, path, server.URL, "", args...)
		var frame struct {
			OK   bool
			Data map[string]json.RawMessage
		}
		if err != nil || diag != "" || json.Unmarshal([]byte(out), &frame) != nil || !frame.OK {
			t.Fatalf("DND %s failed", action)
		}
		return frame.Data
	}
	check := func(want slack.DNDStatus) {
		t.Helper()
		var info slack.DNDStatus
		var users map[string]slack.DNDStatus
		if json.Unmarshal(run("info", "--user=U123")["status"], &info) != nil || info != want {
			t.Fatal("DND info changed the observed window or snooze")
		}
		if json.Unmarshal(run("team", "--users=U123,U456")["users"], &users) != nil {
			t.Fatal("invalid DND team response")
		}
		peer, found := users["U456"]
		if len(users) != 2 || users["U123"] != want || !found || peer != (slack.DNDStatus{}) {
			t.Fatal("DND team differed from the selected user or changed the peer")
		}
	}
	check(scheduled)
	started := run("snooze", "--minutes=1")
	var snooze slack.SnoozeInfo
	if json.Unmarshal(started["snooze"], &snooze) != nil || snooze != active.SnoozeInfo || started["status"] != nil {
		t.Fatal("snooze receipt changed its duration or invented scheduled state")
	}
	check(active)
	ended := run("end-snooze")
	var end struct {
		Enabled *bool `json:"snooze_enabled"`
	}
	if json.Unmarshal(ended["snooze"], &end) != nil || end.Enabled == nil || *end.Enabled || ended["status"] != nil {
		t.Fatal("end receipt did not confirm the snooze ended")
	}
	check(scheduled)
	if writes.Load() != 2 || snoozed.Load() {
		t.Fatal("snooze replayed or remained active")
	}
}
