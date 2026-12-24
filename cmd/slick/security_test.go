package main

import (
	"context"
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
