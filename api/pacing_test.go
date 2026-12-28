package api_test

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/matcra587/slack-cli/api"
	slackgo "github.com/slack-go/slack"
)

func TestSameTierMethodsHaveIndependentPacing(t *testing.T) {
	for _, kind := range []string{"generic", "sdk"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
					return sdkRoutingResponse(r, `{"ok":true,"team_id":"T123","user_id":"U123","channel":"C123","ts":"1746284582.123456","permalink":"https://example.test/post"}`), nil
				})
				client, err := api.NewClient(api.ClientOptions{AuthToken: fixtureToken, HTTPClient: &http.Client{Transport: transport}})
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				if kind == "sdk" {
					if _, err := client.SDK().AuthTestContext(t.Context()); err != nil {
						t.Fatal(err)
					}
					_, err = client.SDK().GetPermalinkContext(t.Context(), &slackgo.PermalinkParameters{Channel: "C123", Ts: "1746284582.123456"})
				} else {
					if err := client.CallWithContext(t.Context(), "auth.test", nil, nil); err != nil {
						t.Fatal(err)
					}
					err = client.CallWithContext(t.Context(), "chat.getPermalink", map[string]any{"channel": "C123", "message_ts": "1746284582.123456"}, nil)
				}
				if err != nil {
					t.Fatal(err)
				}
				if elapsed := time.Since(start); elapsed != 0 {
					t.Fatalf("auth.test delayed a different method by %s", elapsed)
				}
			})
		})
	}
}

func TestGenericAndSDKCallsShareMethodPacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
			return sdkRoutingResponse(r, `{"ok":true,"team_id":"T123","user_id":"U123"}`), nil
		})
		client, err := api.NewClient(api.ClientOptions{AuthToken: fixtureToken, HTTPClient: &http.Client{Transport: transport}})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := client.CallWithContext(t.Context(), "auth.test", nil, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := client.SDK().AuthTestContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("shared auth.test interval = %v", elapsed)
		}
	})
}
