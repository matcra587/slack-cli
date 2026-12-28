package api_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/api"
	slackgo "github.com/slack-go/slack"
)

func TestSDKWebAPIRequiresAcknowledgementAcrossProtocols(t *testing.T) {
	for _, route := range []struct {
		method, payload string
		call            func(context.Context, *slackgo.Client) error
	}{
		{"chat.getPermalink", `"permalink":"https://fixture.invalid/message"`, func(ctx context.Context, c *slackgo.Client) error {
			_, err := c.GetPermalinkContext(ctx, &slackgo.PermalinkParameters{Channel: "C1", Ts: "1746284582.000001"})
			return err
		}},
		{"emoji.list", `"emoji":{}`, func(ctx context.Context, c *slackgo.Client) error {
			_, err := c.GetEmojiContext(ctx)
			return err
		}},
		{"views.open", `"view":{"id":"V1","type":"modal"}`, func(ctx context.Context, c *slackgo.Client) error {
			_, err := c.OpenViewContext(ctx, "trigger", slackgo.ModalViewRequest{})
			return err
		}},
		{"apps.icon.set", `"app_id":"A1"`, func(ctx context.Context, c *slackgo.Client) error {
			return c.SetAppIconContext(ctx, "synthetic", "A1", slackgo.SetAppIconParameters{File: strings.NewReader("icon"), Filename: "icon.png"})
		}},
	} {
		t.Run(route.method, func(t *testing.T) {
			var calls int
			var fields string
			transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != "/api/"+route.method {
					t.Fatal("unexpected endpoint")
				}
				if r.Body != nil {
					if _, err := io.Copy(io.Discard, r.Body); err != nil {
						t.Fatal(err)
					}
				}
				return sdkRoutingResponse(r, "{"+fields+route.payload+"}"), nil
			})
			client := api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: &http.Client{Transport: transport}, NoThrottle: true})
			for _, tc := range []struct{ name, prefix string }{
				{"missing", ""},
				{"failed", `"ok":false,`},
				{"duplicate", `"ok":false,"ok":true,`},
				{"contradictory", `"ok":true,"error":"not_allowed",`},
				{"rejected", `"ok":false,"error":"missing_scope","needed":"test:read",`},
				{"success", `"ok":true,`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					calls, fields = 0, tc.prefix
					err := route.call(t.Context(), client)
					if calls != 1 || (err == nil) != (tc.name == "success") {
						t.Fatalf("calls=%d err=%v", calls, err)
					}
					if tc.name == "rejected" {
						rejection, ok := errors.AsType[slackgo.SlackErrorResponse](err)
						if !ok || rejection.Err != "missing_scope" || rejection.Needed != "test:read" {
							t.Fatal("lost Slack rejection details")
						}
					}
				})
			}
		})
	}
}

func TestSDKSearchRequiresUsableCollections(t *testing.T) {
	for _, tc := range []struct {
		name, method, body string
		valid              bool
	}{
		{"empty messages", "search.messages", `{"ok":true,"messages":{"matches":[]}}`, true},
		{"empty files", "search.files", `{"ok":true,"files":{"matches":[]}}`, true},
		{"both", "search.all", `{"ok":true,"messages":{"matches":[{"ts":"1746284582.123456"}]},"files":{"matches":[{"id":"F1"}]}}`, true},
		{"null messages", "search.messages", `{"ok":true,"messages":{"matches":null}}`, false},
		{"null match", "search.messages", `{"ok":true,"messages":{"matches":[null]}}`, false},
		{"missing timestamp", "search.messages", `{"ok":true,"messages":{"matches":[{}]}}`, false},
		{"missing file ID", "search.files", `{"ok":true,"files":{"matches":[{}]}}`, false},
		{"missing files", "search.all", `{"ok":true,"messages":{"matches":[]}}`, false},
		{"missing messages", "search.all", `{"ok":true,"files":{"matches":[]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/api/"+tc.method {
					t.Fatal("unexpected endpoint")
				}
				return sdkRoutingResponse(r, tc.body), nil
			})
			client := api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: &http.Client{Transport: transport}, NoThrottle: true})
			ctx, params := t.Context(), slackgo.NewSearchParameters()
			var err error
			switch tc.method {
			case "search.messages":
				_, err = client.SearchMessagesContext(ctx, "review", params)
			case "search.files":
				_, err = client.SearchFilesContext(ctx, "review", params)
			case "search.all":
				_, _, err = client.SearchContext(ctx, "review", params)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("want valid=%t, error=%v", tc.valid, err)
			}
		})
	}
}
