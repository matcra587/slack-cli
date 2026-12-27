//go:build integration

package integration_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBinaryHumanFields(t *testing.T) {
	binary := buildSlackBinary(t)
	config := writeStatusUserConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth.test":
			writeJSON(w, `{"ok":true,"team_id":"T123","user_id":"U123"}`)
		case "/api/dnd.info":
			writeJSON(w, `{"ok":true,"dnd_enabled":false,"snooze_enabled":false}`)
		case "/api/dnd.teamInfo":
			if r.FormValue("users") == "U789" {
				writeJSON(w, `{"ok":true,"users":{}}`)
				return
			}
			writeJSON(w, `{"ok":true,"users":{"U456":{"dnd_enabled":true},"U123":{"dnd_enabled":false,"snooze_enabled":true,"snooze_remaining":300}}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	for _, mode := range []string{"auto", "always"} {
		t.Run("auth "+mode, func(t *testing.T) {
			out, stderr, err := runSlackBinary(t, binary, config, server.URL, "", "auth", "status", "--output=human", "--color="+mode)
			if err != nil || stderr != "" || strings.Contains(out, "\x1b") != (mode == "always") {
				t.Fatalf("stdout %q stderr %q error %v", out, stderr, err)
			}
		})
	}
	for _, tc := range []struct {
		name       string
		args, want []string
		deny       string
	}{
		{"auth", []string{"auth", "status"}, []string{"Authenticated"}, "\x1b"},
		{"info", []string{"dnd", "info"}, []string{"dnd_enabled=false"}, "snooze_enabled="},
		{"empty team", []string{"dnd", "team", "--users", "U789"}, []string{"No user settings"}, "map["},
		{"team", []string{"dnd", "team", "--users", "U456,U123"}, []string{"user=U123 dnd_enabled=false snooze_enabled=true snooze_remaining=300\n", "user=U456 dnd_enabled=true\n"}, "map["},
		{"bookmark", []string{"bookmark", "add", "-c", "C123", "--title", "My guide", "--link", "https://example.org", "--dry-run"}, []string{`title="My guide"`, "link=https://example.org"}, "map["},
		{"clear emoji", []string{"bookmark", "edit", "-c", "C123", "--id", "B123", "--emoji=", "--dry-run"}, []string{"clear_emoji=true"}, "map["},
		{"literal emoji", []string{"bookmark", "edit", "-c", "C123", "--id", "B123", "--emoji=clear", "--dry-run"}, []string{"emoji=clear"}, "clear_emoji="},
		{"switch", []string{"auth", "switch", "default"}, []string{"Workspace switched"}, "authenticated="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, err := runSlackBinary(t, binary, config, server.URL, "", append(tc.args, "--color=never", "--output=human")...)
			if err != nil || stderr != "" || strings.Contains(out, tc.deny) {
				t.Fatalf("stdout %q stderr %q error %v", out, stderr, err)
			}
			for _, field := range tc.want {
				_, rest, ok := strings.Cut(out, field)
				if !ok {
					t.Fatalf("missing %q in %q", field, out)
				}
				out = rest
			}
		})
	}
}
