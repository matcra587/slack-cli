package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gechr/x/shell"
	climanifest "github.com/matcra587/slack-cli/internal/cli/manifest"
	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestOAuthScopePresetKeepsDefaultAndExplicitOrganizationScopes(t *testing.T) {
	for _, preset := range []string{"", "messaging", "organize", "full"} {
		t.Run("preset="+preset, func(t *testing.T) {
			want, err := climanifest.PresetScopes(preset)
			if err != nil {
				t.Fatal(err)
			}
			uri, err := url.Parse(oauthAuthorizeURL(oauthAuthorizeParams{
				ClientID:      "synthetic-client",
				RedirectURI:   "http://localhost:43210/callback",
				State:         "synthetic-state",
				CodeChallenge: "synthetic-challenge",
				UserScopes:    want,
			}))
			if err != nil {
				t.Fatal(err)
			}
			scopes := strings.Split(uri.Query().Get("user_scope"), ",")
			if uri.Query().Has("scope") || uri.Query().Get("redirect_uri") != "http://localhost:43210/callback" {
				t.Fatal("desktop login changed redirect or requested bot scopes")
			}
			if !slices.Equal(scopes, want) || uri.Query().Get("state") != "synthetic-state" || uri.Query().Get("code_challenge") != "synthetic-challenge" {
				t.Fatal("consent scopes or OAuth guards changed")
			}
			if (preset == "" || preset == "messaging") && slices.Contains(scopes, "dnd:write") {
				t.Fatal("default consent gained new write scopes")
			}
		})
	}
}

func TestAuthLoginOAuthDefaultRedirectUsesOSAssignedPort(t *testing.T) {
	t.Setenv("SLACK_CLI_CALLBACK_PORT", "")
	if got := defaultOAuthRedirectURL(); got != "http://localhost:0/callback" {
		t.Fatalf("defaultOAuthRedirectURL = %q, want OS-assigned port redirect", got)
	}
}

func TestOAuthRedirectURLAllowsOnlyLocalHTTP(t *testing.T) {
	if _, err := oauthRedirectURL("http://127.0.0.1:53682/callback"); err != nil {
		t.Fatalf("oauthRedirectURL rejected local http redirect URL: %v", err)
	}
	if _, err := oauthRedirectURL("http://localhost:45682/callback"); err != nil {
		t.Fatalf("oauthRedirectURL rejected localhost http redirect URL: %v", err)
	}
	if _, err := oauthRedirectURL("http://example.com/callback"); err == nil {
		t.Fatal("oauthRedirectURL accepted non-local http redirect URL")
	}
	if !strings.HasPrefix(defaultOAuthRedirectURL(), "http://localhost:") {
		t.Fatalf("defaultOAuthRedirectURL = %q, want local http URL", defaultOAuthRedirectURL())
	}
}

func TestAuthLoginInteractivePathUsesHuhForm(t *testing.T) {
	raw, err := os.ReadFile("auth.go")
	if err != nil {
		t.Fatalf("read auth.go: %v", err)
	}
	if !strings.Contains(string(raw), `"charm.land/huh/v2"`) {
		t.Fatalf("auth.go does not import huh for interactive login")
	}
}

func TestAuthLoginFieldHelpExplainsProvisioningInputs(t *testing.T) {
	help := authLoginFieldHelp()
	tests := map[string][]string{
		"workspace":      {"--workspace", "default"},
		"auth_method":    {"OAuth", "token"},
		"token":          {"Slack issues tokens through an app install", "xoxp-", "acts as you", "xoxb-", "acts as the app bot", "keychain"},
		"team_id":        {"https://app.slack.com/client/T8KQ42P9D/C7N2Q8L4P", "T8KQ42P9D", "auth.test"},
		"client_id":      {"OAuth client ID", "Slack app"},
		"oauth_redirect": {"Local HTTP redirect URL", "Slack app", "OAuth settings"},
	}
	for key, fragments := range tests {
		got := help[key]
		if got.Description == "" || got.Placeholder == "" {
			t.Fatalf("%s help = %#v, want description and placeholder", key, got)
		}
		for _, fragment := range fragments {
			if !strings.Contains(got.Description+" "+got.Placeholder, fragment) {
				t.Fatalf("%s help = %#v, want fragment %q", key, got, fragment)
			}
		}
	}
}

func TestAuthLoginFormUsesClibThemeAdapter(t *testing.T) {
	raw, err := os.ReadFile("auth.go")
	if err != nil {
		t.Fatalf("read auth.go: %v", err)
	}
	content := string(raw)
	for _, fragment := range []string{
		`github.com/gechr/clib/theme`,
		"clitheme.LoginHuhTheme",
		"WithTheme(clitheme.LoginHuhTheme",
	} {
		if !strings.Contains(content, fragment) {
			t.Fatalf("auth.go missing theme-aware fragment %q", fragment)
		}
	}
}

func TestOAuthCallbackHandlerWritesStyledHTML(t *testing.T) {
	resultCh := make(chan oauthCallbackResult, 1)
	handler := oauthCallbackHandler("state-1", "/callback", resultCh)
	req := httptest.NewRequest(http.MethodGet, "/callback?code=abc&state=state-1", http.NoBody)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`style="font-family:sans-serif"`, "Authorisation successful"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body = %q, want %q", body, want)
		}
	}
}

func TestDefaultOpenURLSplitsBrowserCommand(t *testing.T) {
	argsPath := filepath.Join(t.TempDir(), "browser-args.txt")
	opener := testutil.WriteShellScript(t, `printf '%s\n' "$@" > "$SLICK_TEST_BROWSER_ARGS"`)
	t.Setenv("SLICK_TEST_BROWSER_ARGS", argsPath)
	t.Setenv("BROWSER", "/bin/sh "+shell.Quote(opener)+" --profile test")

	if err := defaultOpenURL("https://example.com/oauth"); err != nil {
		t.Fatalf("defaultOpenURL returned error: %v", err)
	}

	raw, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(raw), "--profile\ntest\nhttps://example.com/oauth\n"; got != want {
		t.Fatalf("browser args = %q, want %q", got, want)
	}
}

func TestTokenImportAcceptsRotatingAccessTokens(t *testing.T) {
	for _, token := range []string{"xoxe.xoxp-user-access", "xoxe.xoxb-bot-access"} {
		if err := validateLoginTokenContent(token); err != nil {
			t.Errorf("rotating access token rejected: %v", err)
		}
	}
	for _, token := range []string{"xoxe-refresh-only", "xoxe.xapp-app-access", "xoxp-with spaces"} {
		if err := validateLoginTokenContent(token); err == nil {
			t.Error("unsupported or malformed credential accepted")
		}
	}
}

func TestDefaultOpenURLReportsOpenerFailure(t *testing.T) {
	for _, tc := range []struct{ name, browser string }{
		{"no opener", ""},
		{"blank command", "   "},
		{"nonzero exit", "/bin/sh " + shell.Quote(testutil.WriteShellScript(t, "exit 7"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			t.Setenv("BROWSER", tc.browser)
			if err := defaultOpenURL("https://example.com/oauth"); err == nil {
				t.Fatal("opener failure went unreported")
			}
		})
	}
}
