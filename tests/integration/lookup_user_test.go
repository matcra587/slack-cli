//go:build integration

package integration_test

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryLookupUserDetails(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct {
		name, mode string
		args       []string
		calls      string
	}{
		{"email", "json", []string{"--email= A+review@example.test "}, "email"},
		{"profile", "compact", []string{"--user=U123", "--profile"}, "info profile"},
		{"alias with presence", "json", []string{"-u", " reviewer ", "-P", "-p"}, "info profile presence"},
		{"email with profile", "compact", []string{"-e", "A+review@example.test", "--profile"}, "email profile"},
		{"email only human", "human", []string{"-e", "A+review@example.test", "-P=false", "-p=false"}, "email"},
		{"combined", "human", []string{"--email=A+review@example.test", "--profile", "--presence"}, "email profile presence"},
		{"all fields", "json", []string{"-e", "A+review@example.test", "-P", "-p"}, "email profile presence"},
		{"presence only", "compact", []string{"--email=A+review@example.test", "--presence"}, "email presence"},
		{"defaults", "json", []string{"--user=U123", "--profile=false"}, "info"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const user = `{"ok":true,"user":{"id":"U123","name":"reviewer","tz":"Europe/London","profile":{"status_text":"Review complete","email":"private@example.test"}}}`
			methods := map[string]string{"email": "users.lookupByEmail", "info": "users.info", "profile": "users.profile.get", "presence": "users.getPresence"}
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
					r := testutil.JSONResponse(`{"ok":true,"team_id":"T123","user_id":"U1"}`)
					var scopes []string
					if strings.Contains(tc.calls, "email") {
						scopes = append(scopes, "users:read.email")
					}
					if strings.Contains(tc.calls, "info") || strings.Contains(tc.calls, "presence") {
						scopes = append(scopes, "users:read")
					}
					if strings.Contains(tc.calls, "profile") {
						scopes = append(scopes, "users.profile:read")
					}
					r.Header.Set("X-OAuth-Scopes", strings.Join(scopes, ","))
					return r
				},
				"users.lookupByEmail": func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(user) },
				"users.info":          func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(user) },
				"users.getPresence": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"presence":"away"}`)
				},
				"users.profile.get": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"profile":{"display_name":"Alex","real_name":"Alex Doe","title":"Reviewer","pronouns":"they/them","status_emoji":":eyes:","status_expiration":1800000000,"email":"private@example.test","phone":"private","fields":{"X":{"value":"private"}}}}`)
				},
			})
			args := append([]string{"lookup", "user", "--output=" + tc.mode, "--no-throttle", "--color=never"}, tc.args...)
			path := filepath.Join(t.TempDir(), "config.toml")
			const cfg = `schema_version="1"
default_workspace="other"
[workspaces.other]
name="other"
team_id="T456"
token_type="bot"
token_ref="env:UNUSED_TEST_TOKEN"
[workspaces.fixture]
name="fixture"
team_id="T123"
token_type="bot"
token_ref="env:SLACK_TEST_TOKEN"
[workspaces.fixture.aliases]
reviewer=" U123 "
`
			if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}
			args = append(args, "--workspace=fixture")
			out, diagnostic, err := runSlackBinary(t, binary, path, server.BaseURL(), "", args...)
			if err != nil || diagnostic != "" || strings.Contains(out, "private") || strings.Contains(out, "xoxb-test") {
				t.Fatalf("exit=%v out=%s stderr=%s", err, out, diagnostic)
			}
			if len(server.Requests("auth.test")) != 1 || len(server.Requests("users.list")) != 0 {
				t.Fatal("unexpected preflight or list")
			}
			for key, method := range methods {
				requests := server.Requests(method)
				if len(requests) > 1 || (len(requests) == 1) != strings.Contains(tc.calls, key) {
					t.Fatalf("%s requests=%d", method, len(requests))
				}
				if len(requests) == 0 {
					continue
				}
				field, value := "user", "U123"
				if key == "email" {
					field, value = "email", "A+review@example.test"
				}
				want := url.Values{"token": {"xoxb-test"}, field: {value}}
				if key == "info" {
					want.Set("include_locale", "true")
				}
				if requests[0].Method != "POST" || !reflect.DeepEqual(requests[0].Form, want) {
					t.Errorf("wrong %s target or options", method)
				}
			}
			presence := strings.Contains(tc.calls, "presence")
			if !strings.Contains(out, "U123") || !strings.Contains(out, "Review complete") || strings.Contains(out, "away") != presence {
				t.Fatalf("wrong user details: %s", out)
			}
			profile := strings.Contains(tc.calls, "profile")
			if tc.mode == "human" {
				if !profile {
					if strings.Contains(out, "display_name") || strings.Contains(out, "A+review@example.test") {
						t.Fatal("unexpected profile or selector in output")
					}
					return
				}
				for _, value := range []string{"Alex", "Alex Doe", "Reviewer", "they/them", ":eyes:", "1800000000"} {
					if !strings.Contains(out, value) {
						t.Errorf("missing %s in %s", value, out)
					}
				}
				return
			}
			var frame struct {
				OK   bool
				Meta struct{ Command, Workspace string }
				Data json.RawMessage
				User struct{ Profile map[string]any }
			}
			if err := json.Unmarshal([]byte(out), &frame); err != nil {
				t.Fatal(err)
			}
			if tc.mode == "json" {
				if !frame.OK || frame.Meta.Command != "lookup.user" || frame.Meta.Workspace != "fixture" {
					t.Fatalf("wrong envelope: %s", out)
				}
				if err := json.Unmarshal(frame.Data, &frame); err != nil {
					t.Fatal(err)
				}
			}
			got := frame.User.Profile
			if (got != nil) != profile || strings.Contains(out, `"profile":`) != profile {
				t.Fatalf("profile=%v", got)
			}
			if profile && (len(got) != 6 || got["display_name"] != "Alex" || got["real_name"] != "Alex Doe" || got["title"] != "Reviewer" || got["pronouns"] != "they/them" || got["status_emoji"] != ":eyes:" || got["status_expiration"] != float64(1800000000)) {
				t.Fatalf("profile=%v", got)
			}
		})
	}
}

func TestBinaryLookupUserDetailsFailures(t *testing.T) {
	binary := buildSlackBinary(t)
	const email = "--email=person@example.test"
	for _, tc := range []struct {
		name, mode      string
		args            []string
		code            int
		calls, response string
	}{
		{"mismatched ID", "json", []string{"--user=U123", "--profile", "--presence"}, 5, "auth info", `{"ok":true,"user":{"id":"U_OTHER"}}`},
		{"short selector conflict", "json", []string{"-e", "person@example.test", "-u", "U123"}, 4, "", ""},
		{"invalid boolean", "json", []string{email, "-P=unknown"}, 4, "", ""},
		{"display name", "json", []string{"--email=Person <person@example.test>"}, 4, "", ""},
		{"both selectors", "json", []string{email, "--user=U123"}, 4, "", ""},
		{"blank", "human", []string{"--email= "}, 4, "", ""},
		{"invalid", "compact", []string{"--email=not-an-address"}, 4, "", ""},
		{"multiple", "json", []string{"--email=a@example.test,b@example.test"}, 4, "", ""},
		{"cursor", "json", []string{email, "--cursor="}, 4, "", ""},
		{"limit", "json", []string{email, "--max-items=0"}, 4, "", ""},
		{"filter", "json", []string{email, "--filter=alex"}, 4, "", ""},
		{"deleted", "json", []string{email, "--include-deleted=false"}, 4, "", ""},
		{"list profile", "json", []string{"--profile"}, 4, "", ""},
		{"email permission", "human", []string{email}, 1, "auth", ""},
		{"profile permission", "json", []string{email, "--profile"}, 1, "auth", ""},
		{"presence permission", "compact", []string{email, "--presence"}, 1, "auth", ""},
		{"missing user", "json", []string{email, "--profile"}, 2, "auth email", `{"ok":false,"error":"users_not_found"}`},
		{"missing scope", "compact", []string{email, "--profile"}, 1, "auth email profile", `{"ok":false,"error":"missing_scope","needed":"users.profile:read"}`},
		{"incomplete profile", "json", []string{email, "--profile", "--presence"}, 5, "auth email profile", `{"ok":true,"profile":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
					r := testutil.JSONResponse(`{"ok":true,"team_id":"T123","user_id":"U1"}`)
					switch tc.name {
					case "email permission":
						r.Header.Set("X-OAuth-Scopes", "users:read")
					case "profile permission", "presence permission":
						r.Header.Set("X-OAuth-Scopes", "users:read.email")
					}
					return r
				},
				"users.info": func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(tc.response) },
				"users.lookupByEmail": func(testutil.SlackRequest) testutil.SlackResponse {
					if !strings.Contains(tc.calls, "profile") {
						return testutil.JSONResponse(tc.response)
					}
					return testutil.JSONResponse(`{"ok":true,"user":{"id":"U123"}}`)
				},
				"users.profile.get": func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(tc.response) },
			})
			args := append([]string{"lookup", "user", "--output=" + tc.mode, "--no-throttle", "--color=never"}, tc.args...)
			out, diagnostic, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), "", args...)
			if exitCode(err) != tc.code || strings.Contains(out+diagnostic, "U_OTHER") {
				t.Fatalf("exit=%v out=%s stderr=%s", err, out, diagnostic)
			}
			for key, method := range map[string]string{"auth": "auth.test", "list": "users.list", "email": "users.lookupByEmail", "info": "users.info", "profile": "users.profile.get", "presence": "users.getPresence"} {
				if count := len(server.Requests(method)); count > 1 || (count == 1) != strings.Contains(tc.calls, key) {
					t.Errorf("%s requests=%d", method, count)
				}
			}
			if tc.mode == "human" {
				if out != "" || tc.code == 4 && !strings.Contains(diagnostic, "--email") || tc.code == 1 && !strings.Contains(diagnostic, "users:read.email") {
					t.Fatalf("out=%s stderr=%s", out, diagnostic)
				}
				return
			}
			var frame struct {
				OK   bool
				Data json.RawMessage
				Meta struct {
					Command string
					Code    int `json:"exit_code"`
				}
				Errors []struct {
					Type    string
					Details struct {
						Needed []string
						Match  string `json:"needed_match"`
					}
				}
			}
			if diagnostic != "" || json.Unmarshal([]byte(out), &frame) != nil || frame.OK || string(frame.Data) != "null" || frame.Meta.Command != "lookup.user" || frame.Meta.Code != tc.code || len(frame.Errors) != 1 {
				t.Fatalf("out=%s stderr=%s", out, diagnostic)
			}
			want := map[int]string{1: "auth_failure", 2: "not_found", 4: "validation_error", 5: "server_error"}
			if tc.code == 1 {
				needed, match := "users.profile:read", "all"
				if tc.name == "presence permission" {
					needed = "users:read"
				}
				if tc.name == "missing scope" {
					match = "reported"
				}
				details := frame.Errors[0].Details
				if !reflect.DeepEqual(details.Needed, []string{needed}) || details.Match != match {
					t.Fatalf("wrong scope: %s", out)
				}
			}
			if frame.Errors[0].Type != want[tc.code] {
				t.Fatalf("wrong error: %s", out)
			}
		})
	}
}
