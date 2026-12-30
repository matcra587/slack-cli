package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	climanifest "github.com/matcra587/slack-cli/internal/cli/manifest"
	"github.com/matcra587/slack-cli/internal/config"
)

func TestAuthLoginOAuthShortFlagsUseExactPKCECallback(t *testing.T) {
	messaging, err := climanifest.PresetScopes("messaging")
	if err != nil {
		t.Fatal(err)
	}
	combined := append(slices.Clone(messaging), "search:read")
	slices.Sort(combined)
	noDMs := []string{"channels:history", "channels:read", "groups:history", "groups:read", "reactions:read", "users:read"}
	readonly := []string{"channels:history", "channels:read", "groups:history", "groups:read", "im:history", "im:read", "mpim:history", "mpim:read", "reactions:read", "users:read"}
	allDMs := []string{"channels:history", "channels:read", "chat:write", "groups:history", "groups:read", "im:history", "im:read", "im:write", "mpim:history", "mpim:read", "mpim:write", "reactions:read", "users:read"}
	for _, tc := range []struct {
		name                         string
		mode                         string
		port, topLevelUser, sameTeam bool
		flags, want                  []string
		grant                        string
		extra, missing               int
	}{
		{name: "redirect with bot token", want: messaging},
		{name: "explicit profile alongside same team", port: true, sameTeam: true, flags: []string{"--workspace=OAuth", "--scope=users:read,users.profile:read"}, want: []string{"users.profile:read", "users:read"}, grant: "users:read,users.profile:read"},
		{name: "omitted grant human", port: true, mode: "human", flags: []string{"--scope=users:read"}, want: []string{"users:read"}},
		{name: "omitted grant compact", port: true, mode: "compact", flags: []string{"--scopes=users:read"}, want: []string{"users:read"}},
		{name: "missing scope human", port: true, mode: "human", flags: []string{"--scope=users:read,users.profile:read"}, want: []string{"users.profile:read", "users:read"}, grant: "users:read", missing: 1},
		{name: "top-level user grant", topLevelUser: true, flags: []string{"--scope=chat:write"}, want: []string{"chat:write"}, extra: 1, missing: 1},
		{name: "port with user token", port: true, flags: []string{"-P", "messaging,search"}, want: combined},
		{name: "readonly without DMs broader grant", port: true, flags: []string{"-P", "readonly,-dms"}, want: noDMs, grant: strings.Join(allDMs, ","), extra: 7},
		{name: "readonly exact grant", port: true, flags: []string{"-P", "readonly"}, want: readonly, grant: strings.Join(readonly, ",")},
		{name: "post without DMs narrower grant", port: true, flags: []string{"-P", "readonly,-dms,post"}, want: []string{"channels:history", "channels:read", "chat:write", "groups:history", "groups:read", "reactions:read", "users:read"}, grant: strings.Join(noDMs, ","), missing: 1, mode: "compact"},
		{name: "post with DMs mixed grant", port: true, flags: []string{"-P", "readonly,post,dms"}, want: allDMs, grant: strings.Join(readonly, ",") + ",files:write", extra: 1, missing: 3, mode: "human"},
		{name: "untrusted scope", port: true, flags: []string{"--scope=chat:write"}, want: []string{"chat:write"}, grant: "chat:write,synthetic-private-scope, synthetic-private-scope", extra: 1, mode: "human"},
		{
			name: "exclude DMs", port: true,
			flags: []string{"-P", "messaging,-dms"},
			want: []string{
				"channels:history", "channels:read", "chat:write", "groups:history", "groups:read",
				"reactions:read", "reactions:write", "users:read", "users:read.email",
			},
		},
		{
			name: "exact scopes", port: true, grant: "search:read, chat:write,chat:write",
			flags: []string{"--scope", "chat:write, search:read,chat:write"},
			want:  []string{"chat:write", "search:read"},
		},
		{
			name: "repeated scopes", port: true, grant: "search:read,chat:write,users:read", extra: 1, mode: "compact",
			flags: []string{"--scope", "search:read", "-S", "chat:write"},
			want:  []string{"chat:write", "search:read"},
		},
		{name: "plural alias", port: true, flags: []string{"--scopes=search:read"}, want: []string{"search:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var redirect, challenge string
			client := &http.Client{Transport: authStatusTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				hash := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
				if r.Method != http.MethodPost || r.URL.Path != "/api/oauth.v2.access" || r.URL.RawQuery != "" || len(r.PostForm) != 4 || r.PostForm.Get("client_id") != "synthetic-client" || r.PostForm.Get("code") != "synthetic-code" || r.PostForm.Get("redirect_uri") != redirect || r.PostForm.Get("code_verifier") == "" || base64.RawURLEncoding.EncodeToString(hash[:]) != challenge || r.Header.Get("Authorization") != "" {
					t.Error("OAuth short flags changed PKCE exchange method, encoding, client, callback or secret-free authentication")
				}
				body := `{"ok":true,"access_token":"xoxb-synthetic-oauth","token_type":"bot","scope":"files:write","refresh_token":"xoxe-synthetic-refresh","expires_in":3600,"team":{"id":"T_OAUTH","name":"OAuth Team"},"unknown_secret":"synthetic-private-oauth-data"}`
				if tc.port {
					body = `{"ok":true,"access_token":"xoxb-unselected-synthetic-token","scope":"files:write","authed_user":{"id":"U_ACTOR","access_token":"xoxe.xoxp-synthetic-oauth","refresh_token":"xoxe-synthetic-refresh","expires_in":3600},"team":{"id":"T_OAUTH","name":"OAuth Team"},"unknown_secret":"synthetic-private-oauth-data"}`
					if tc.grant != "" {
						body = strings.Replace(body, `"authed_user":{`, fmt.Sprintf(`"authed_user":{"scope":%q,`, tc.grant), 1)
					}
				} else if tc.topLevelUser {
					body = strings.Replace(body, `"token_type":"bot"`, `"token_type":"user"`, 1)
					body = strings.Replace(body, "xoxb-synthetic-oauth", "xoxp-synthetic-oauth", 1)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			opener := func(raw string) error {
				authorize, err := url.Parse(raw)
				if err != nil {
					return err
				}
				query := authorize.Query()
				redirect, challenge = query.Get("redirect_uri"), query.Get("code_challenge")
				callback, err := url.Parse(redirect)
				if err != nil || (callback.Hostname() != "127.0.0.1" && callback.Hostname() != "localhost") ||
					callback.Port() == "0" || callback.Port() == "" || callback.Path != "/callback" ||
					challenge == "" || query.Get("code_challenge_method") != "S256" ||
					query.Get("client_id") != "synthetic-client" || query.Get("state") == "" {
					return errors.New("invalid synthetic OAuth authorization or assigned callback")
				}
				if query.Has("scope") || !slices.Equal(query["user_scope"], []string{strings.Join(tc.want, ",")}) {
					t.Errorf("expected only user_scope=%v, got %v", tc.want, query["user_scope"])
				}
				callbackQuery := callback.Query()
				callbackQuery.Set("code", "synthetic-code")
				callbackQuery.Set("state", query.Get("state"))
				callback.RawQuery = callbackQuery.Encode()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callback.String(), nil)
				if err != nil {
					return err
				}
				response, err := (&http.Client{Timeout: time.Second}).Do(req)
				if err != nil {
					return err
				}
				defer func() { _ = response.Body.Close() }()
				if response.StatusCode != 200 {
					return errors.New("synthetic OAuth callback rejected")
				}
				return nil
			}
			path := filepath.Join(t.TempDir(), "config.toml")
			store := config.NewMemoryCredentialStore()
			now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
			mode := tc.mode
			if mode == "" {
				mode = "json"
			}
			args := []string{"auth", "login", "-m", "oauth", "-C", "synthetic-client", "--output=" + mode, "--color=never"}
			if !tc.sameTeam {
				args = append(args, "--workspace-name=OAuth")
			}
			args = append(args, tc.flags...)
			if tc.port {
				args = append(args, "-p", "0")
			} else {
				args = append(args, "-r", "http://127.0.0.1:0/callback")
			}
			var prior *config.Config
			if tc.sameTeam {
				prior = authTestConfig()
				original := prior.Workspaces["default"]
				original.TeamID = "T_OAUTH"
				prior.Workspaces["default"] = original
				if err := store.Set("slack-cli", "default", "xoxb-synthetic-previous"); err != nil {
					t.Fatal(err)
				}
			}
			out, diagnostic, err := executeAuthRootWithOptions(t, prior, path, store, "http://127.0.0.1:1", strings.NewReader(""), false, args, func(runtime *RootRuntime) { runtime.HTTPClient = client }, WithOAuthTimeout(2*time.Second), WithURLOpener(opener), WithNow(func() time.Time { return now }))
			if err != nil || calls.Load() != 1 {
				t.Fatalf("short OAuth flow failed or replayed exchange: %v calls=%d", err, calls.Load())
			}
			stored, err := store.Get("slack-cli", "OAuth")
			if err != nil {
				t.Fatal(err)
			}
			payload, err := config.DecodeCredential(stored)
			wantToken, wantType := "xoxb-synthetic-oauth", config.TokenTypeBot
			if tc.port {
				wantToken, wantType = "xoxe.xoxp-synthetic-oauth", config.TokenTypeUser
			} else if tc.topLevelUser {
				wantToken, wantType = "xoxp-synthetic-oauth", config.TokenTypeUser
			}
			var fields map[string]any
			if err != nil || payload.AccessToken != wantToken || payload.RefreshToken != "xoxe-synthetic-refresh" || payload.ClientID != "synthetic-client" || payload.ExpiresAt == nil || !payload.ExpiresAt.Equal(now.Add(time.Hour)) || json.Unmarshal([]byte(stored), &fields) != nil || len(fields) != 4 {
				t.Error("OAuth flags lost reviewed credential fields or selected wrong token")
			}
			cfg, err := config.LoadFile(path)
			if err != nil || cfg.Workspaces["OAuth"].TokenType != wantType || cfg.Workspaces["OAuth"].TeamID != "T_OAUTH" || cfg.Workspaces["OAuth"].TeamName != "OAuth Team" {
				t.Error("OAuth flags lost canonical workspace or token type")
			}
			if prior != nil {
				unchanged, err := store.Get("slack-cli", "default")
				if err != nil || unchanged != "xoxb-synthetic-previous" || cfg.DefaultWorkspace != "default" || len(cfg.Workspaces) != 3 || cfg.Workspaces["default"].TeamID != "T_OAUTH" || cfg.Workspaces["default"].TokenRef != "keychain:slack-cli/default" {
					t.Fatal("explicit login changed existing same-team profile")
				}
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "scope") || strings.Contains(string(raw), "files:write") {
				t.Error("OAuth grants leaked into stored configuration")
			}
			for _, secret := range []string{wantToken, "xoxb-unselected-synthetic-token", "xoxe-synthetic-refresh", "synthetic-private-oauth-data", "synthetic-private-scope", "synthetic-code"} {
				if strings.Contains(out+diagnostic+string(raw), secret) {
					t.Error("OAuth flags exposed sensitive response or exchange fields")
				}
			}
			if strings.Contains(out+diagnostic, "files:write") || strings.Contains(out+diagnostic, "chat:write") {
				t.Error("OAuth response exposed raw scopes")
			}
			mismatch := tc.extra != 0 || tc.missing != 0
			if mode == "human" {
				warning := fmt.Sprintf("%d extra, %d missing", tc.extra, tc.missing)
				if !strings.Contains(out, "Login complete") || (!mismatch && diagnostic != "") || (mismatch && !strings.Contains(diagnostic, warning)) {
					t.Fatalf("wrong human scope warning: %s %s", out, diagnostic)
				}
				return
			}
			if diagnostic != "" {
				t.Fatalf("unexpected machine diagnostics: %s", diagnostic)
			}
			data := json.RawMessage(out)
			if mode == "json" {
				var frame struct {
					OK   bool
					Meta struct{ Command, Workspace string }
					Data json.RawMessage
				}
				if json.Unmarshal([]byte(out), &frame) != nil || !frame.OK || frame.Meta.Command != "auth.login" || frame.Meta.Workspace != "OAuth" {
					t.Fatal("OAuth flags lost machine result metadata")
				}
				data = frame.Data
			}
			var result struct {
				Workspace     string
				ScopeMismatch *struct{ Extra, Missing int } `json:"scope_mismatch"`
			}
			if json.Unmarshal(data, &result) != nil || result.Workspace != "OAuth" {
				t.Fatal("wrong login result")
			}
			if (result.ScopeMismatch != nil) != mismatch || strings.Contains(out, `"scope_mismatch"`) != mismatch || (mismatch && (result.ScopeMismatch.Extra != tc.extra || result.ScopeMismatch.Missing != tc.missing)) {
				t.Fatalf("wrong scope mismatch: %s", out)
			}
		})
	}
}
