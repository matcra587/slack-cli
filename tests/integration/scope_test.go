//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

func TestBinaryScopeFailuresUseOneNeededShape(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct {
		name, header, body, match string
		history, send             bool
		needed                    []string
		calls                     int32
	}{
		{name: "send preflight", send: true, header: "users:read", match: "all", needed: []string{"chat:write"}},
		{name: "any preflight", history: true, header: "chat:write", match: "any", needed: []string{"channels:history", "groups:history", "im:history", "mpim:history"}},
		{name: "missing names", body: `{"ok":false,"error":"missing_scope"}`, calls: 1},
		{name: "unsafe name", body: `{"ok":false,"error":"missing_scope","needed":"credential:synthetic-private-value"}`, calls: 1},
		{name: "preflight", header: "chat:write", match: "all", needed: []string{"reactions:write"}},
		{name: "structured", body: slackfixture.MissingScope(t, "reactions.add", "reactions:write"), match: "reported", needed: []string{"reactions:write"}, calls: 1},
		{name: "multiple reported scopes", history: true, body: `{"ok":false,"error":"missing_scope","needed":"channels:history,groups:history"}`, match: "reported", needed: []string{"channels:history", "groups:history"}, calls: 1},
		{name: "metadata", header: "reactions:write", body: `{"ok":false,"error":"missing_scope","response_metadata":{"messages":["missing required scope: reactions:write"]}}`, match: "reported", needed: []string{"reactions:write"}, calls: 1},
	} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				const token = "xoxp-synthetic-binary-scope"
				method := "/api/reactions.add"
				args := []string{"react", "add", "--channel=C123", "--timestamp=1746284582.123456", "--emoji=rocket"}
				if tc.send {
					method = "/api/chat.postMessage"
					args = []string{"message", "send", "--channel=C123", "--message=Review complete"}
				}
				if tc.history {
					method = "/api/conversations.history"
					args = []string{"history", "list", "--channel=C123"}
				}
				var calls, auth atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if err := r.ParseForm(); err != nil {
						t.Error(err)
					}
					if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.PostForm.Get("token") != token {
						t.Error("wrong method or synthetic authentication")
					}
					switch r.URL.Path {
					case "/api/auth.test":
						auth.Add(1)
						w.Header().Set("X-OAuth-Scopes", tc.header)
						writeAuthTest(w, "T123")
					case "/api/conversations.info":
						writeJSON(w, `{"ok":true,"channel":{"id":"C123","name":"fixture"}}`)
					case method:
						calls.Add(1)
						writeJSON(w, tc.body)
					default:
						t.Errorf("unexpected method: %s", r.URL.Path)
						writeJSON(w, `{"ok":false,"error":"method_not_found"}`)
					}
				}))
				defer server.Close()
				isolated := t.TempDir()
				configPath := filepath.Join(isolated, "config.toml")
				cfg := "schema_version=\"1\"\ndefault_workspace=\"fixture\"\n[workspaces.fixture]\nname=\"fixture\"\nteam_id=\"T123\"\ntoken_type=\"user\"\ntoken=\"env:SLICK_SCOPE_FIXTURE_TOKEN\"\n"
				if err := os.WriteFile(configPath, []byte(cfg), 0o600); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, binary, append(args, "--output="+mode, "--no-throttle", "--timeout=8s")...)
				cmd.Env = []string{"HOME=" + isolated, "SLICK_CONFIG=" + configPath, "SLICK_SCOPE_FIXTURE_TOKEN=" + token, "SLACK_CLI_BASE_URL=" + server.URL}
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				err := cmd.Run()
				combined := stdout.String() + stderr.String()
				if ctx.Err() != nil || exitCode(err) != 1 || strings.Contains(combined, token) || strings.Contains(combined, "synthetic-private-value") || auth.Load() != 1 || calls.Load() != tc.calls {
					t.Fatalf("wrong scope failure: err=%v stdout=%s stderr=%s", err, &stdout, &stderr)
				}
				if !strings.Contains(combined, "slick auth login") || !strings.Contains(combined, "--scope") && len(tc.needed) > 0 {
					t.Fatalf("missing scope guidance: %s", combined)
				}
				if len(tc.needed) > 0 && (!strings.Contains(combined, "--scope-preset") || !strings.Contains(combined, "existing scopes") && !strings.Contains(combined, "other scopes")) {
					t.Fatal("recovery must preserve previously requested permissions")
				}
				if strings.Contains(combined, "--force") {
					t.Fatal("recovery should not overwrite a profile")
				}
				if tc.match == "any" && !strings.Contains(combined, "this conversation") {
					t.Fatal("missing conversation-specific guidance")
				}
				if tc.match == "reported" && len(tc.needed) > 1 && !strings.Contains(combined, "Check which scopes apply") {
					t.Fatal("reported scopes may be alternatives")
				}
				if len(tc.needed) == 0 && !strings.Contains(combined, "app owner") {
					t.Fatalf("missing scope guidance: %s", combined)
				}
				if mode == "human" {
					if stdout.Len() != 0 || !strings.Contains(stderr.String(), "auth_failure") {
						t.Fatalf("missing human guidance: %s", combined)
					}
					if strings.Contains(combined, "needed=") || strings.Contains(combined, "needed_match=") || !strings.Contains(combined, "\n  ") {
						t.Fatalf("expected a separate recovery step without machine fields: %s", combined)
					}
					if len(tc.needed) > 0 && strings.Count(combined, strings.Join(tc.needed, ",")) != 1 {
						t.Fatalf("show the missing scopes once: %s", combined)
					}
					if tc.match == "any" && !strings.Contains(stderr.String(), "one of") {
						t.Fatal("lost alternative scope requirement")
					}
					return
				}
				if stderr.Len() != 0 {
					t.Fatalf("unexpected machine stderr: %s", stderr.String())
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(stdout.Bytes(), &fields); err != nil {
					t.Fatal(err)
				}
				if len(fields) != 4 || string(fields["ok"]) != "false" || string(fields["data"]) != "null" {
					t.Fatal("scope failure lost the common envelope")
				}
				var errors []struct {
					Type    string `json:"type"`
					Exit    int    `json:"exit_code"`
					Details struct {
						Action string   `json:"action"`
						Needed []string `json:"needed"`
						Match  string   `json:"needed_match"`
					} `json:"details"`
				}
				if err := json.Unmarshal(fields["errors"], &errors); err != nil {
					t.Fatal(err)
				}
				if len(errors) != 1 || errors[0].Type != "auth_failure" || errors[0].Exit != 1 || !reflect.DeepEqual(errors[0].Details.Needed, tc.needed) || errors[0].Details.Match != tc.match {
					t.Fatal("scope names, array type or requirement meaning changed")
				}
				action := errors[0].Details.Action
				if !strings.Contains(action, "slick auth login") {
					t.Fatalf("missing scope remediation: %s", stdout.String())
				}
			})
		}
	}
}
