package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/config"
	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestUntrustedEndpointRejectedBeforeCredentialLookup(t *testing.T) {
	t.Setenv("SLACK_CLI_BASE_URL", "https://untrusted.invalid")
	resolver := WithTokenResolver(TokenResolverFunc(func(context.Context, config.WorkspaceProfile) (string, error) {
		t.Fatal("resolved credentials for untrusted endpoint")
		return "", nil
	}))
	for _, args := range [][]string{
		{"auth", "status"}, {"api", "call", "users.info", "--field=user=U1"}, {"message", "send", "--channel=C123", "--message=hello"},
	} {
		out, diag, err := executeAuthRootWithOptions(t, authTestConfig(), filepath.Join(t.TempDir(), "config.toml"), config.NewMemoryCredentialStore(), "", strings.NewReader(""), false, append(args, "--output=json"), resolver)
		if err == nil || !strings.Contains(out, "untrusted Slack API endpoint") || strings.Contains(out+diag, "untrusted.invalid") {
			t.Errorf("%v did not safely reject the endpoint: %s %s %v", args, out, diag, err)
		}
	}
}

func TestMutationsRequireVerifiedWorkspace(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"missing", `{"ok":true}`}, {"different", `{"ok":true,"team_id":"T_OTHER"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"auth.test": func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(tc.body) },
			})
			for _, args := range [][]string{
				{"message", "send", "--channel=C123", "--message=hello"},
				{"api", "call", "chat.postMessage", "--force", "--field=channel=C123", "--field=text=hello"},
			} {
				out, diag, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(), "", append(args, "--output=json"))
				if err == nil || !strings.Contains(out, "workspace_mismatch") {
					t.Errorf("%v: expected workspace_mismatch, got %s %s %v", args, out, diag, err)
				}
			}
			if len(server.Requests("chat.postMessage")) != 0 {
				t.Fatal("wrote to unverified workspace")
			}
		})
	}
}

func TestAuthLogoutOnlyRevokesSavedCredential(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("SLACK_CLI_TOKEN_DEFAULT", "xoxb-override")
	cfg := authTestConfig()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := config.SaveFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	store := config.NewMemoryCredentialStore()
	secret, err := config.EncodeCredential(config.CredentialPayload{AccessToken: "xoxb-saved"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("slack-cli", "default", secret); err != nil {
		t.Fatal(err)
	}
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"auth.revoke": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"revoked":true}`)
		},
	})
	out, diag, err := executeAuthRoot(t, cfg, path, store, server.BaseURL(), []string{"auth", "logout", "default", "--output=json"})
	if err != nil || !strings.Contains(out, `"revoked":true`) || !strings.Contains(out, `"credential_deleted":true`) || strings.Contains(out+diag, "xoxb-") {
		t.Fatalf("logout returned an incorrect or unsafe result: %v", err)
	}
	requests := server.Requests("auth.revoke")
	if len(requests) != 1 || requests[0].Form.Get("token") != "xoxb-saved" {
		t.Fatal("logout did not revoke exactly the saved token")
	}
	if _, err := store.Get("slack-cli", "default"); !errors.Is(err, config.ErrCredentialNotFound) {
		t.Fatal("saved credential still present")
	}
}

func TestLoginProtectsRetainedKeychainEntry(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"team_id":"T123","team":"Test"}`)
		},
	})
	for _, tc := range []struct{ name, flag, want string }{
		{"missing profile", "--team-id=T123", "--force"},
		{"conflicting workspace", "--team-id=T456", "team-id does not match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			store := config.NewMemoryCredentialStore()
			if err := store.Set("slack-cli", "retained", "existing"); err != nil {
				t.Fatal(err)
			}
			args := []string{"auth", "login", "--workspace-name=retained", "--method=token", "--token-stdin", "--output=json", tc.flag}
			out, _, err := executeAuthRootWithInput(t, nil, path, store, server.BaseURL(), strings.NewReader("xoxb-synthetic-login"), false, args)
			if err == nil || !strings.Contains(out, tc.want) {
				t.Fatalf("expected %q rejection: %s %v", tc.want, out, err)
			}
			if got, err := store.Get("slack-cli", "retained"); err != nil || got != "existing" {
				t.Fatal("login changed another credential")
			}
		})
	}
}
