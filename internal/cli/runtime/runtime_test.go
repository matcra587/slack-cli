package runtime_test

import (
	"context"
	"testing"

	"github.com/matcra587/slack-cli/internal/cli/runtime"
	"github.com/matcra587/slack-cli/internal/config"
)

func TestTokenResolverInterfacePropagatesContext(t *testing.T) {
	// Verify that TokenResolverFunc satisfies the TokenResolver interface with the new ctx signature.
	called := false
	var resolver runtime.TokenResolver = runtime.TokenResolverFunc(func(ctx context.Context, profile config.WorkspaceProfile) (string, error) {
		if ctx == nil {
			t.Fatal("context was nil")
		}
		called = true
		return "xoxb-test", nil
	})
	token, err := resolver.ResolveToken(context.Background(), config.WorkspaceProfile{})
	if err != nil {
		t.Fatalf("ResolveToken returned error: %v", err)
	}
	if token != "xoxb-test" {
		t.Fatalf("token = %q, want xoxb-test", token)
	}
	if !called {
		t.Fatal("TokenResolverFunc was not called")
	}
}

func TestCacheScopeRejectsOtherWorkspaceIdentities(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("SLACK_CLI_TOKEN", "")
	t.Setenv("SLACK_CLI_TOKEN_TEST", "")
	t.Setenv("SLICK_TEST_ENV", "first")
	rt := runtime.RootRuntime{ConfigPath: "one.toml"}
	profile := config.WorkspaceProfile{Name: "test", TeamID: "T1", TokenRef: "env:SLICK_TEST_ENV"}
	if _, err := rt.CacheScope(profile).Write("users", []byte(`{"users":[{"id":"U1"}]}`)); err != nil {
		t.Fatal(err)
	}
	check := func(change string, want bool) {
		t.Helper()
		entry, ok, _, err := rt.CacheScope(profile).Read("users", 0)
		if err != nil || ok != want || (!want && entry.Data != nil) {
			t.Errorf("%s: cache hit=%t, want %t, err=%v", change, ok, want, err)
		}
	}
	check("same profile", true)
	rt.ConfigPath = "two.toml"
	check("different config", false)
	rt.ConfigPath = "one.toml"
	profile.TeamID = "T2"
	check("different team", false)
	profile.TeamID = "T1"
	profile.TokenRef = "keychain:slack-cli/test"
	check("different provider", false)
	profile.TokenRef = "env:SLICK_TEST_ENV"
	t.Setenv("SLICK_TEST_ENV", "second")
	check("rotated token", false)
	t.Setenv("SLICK_TEST_ENV", "first")
	t.Setenv("SLACK_CLI_TOKEN_TEST", "override")
	check("temporary override", false)
}
