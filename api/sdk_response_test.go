package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/matcra587/slack-cli/api"
	slackgo "github.com/slack-go/slack"
)

func TestKickAcknowledgementWithWarnings(t *testing.T) {
	calls := 0
	transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		var params struct{ Channel, User string }
		if calls == 1 {
			params.Channel, params.User = r.FormValue("channel"), r.FormValue("user")
		} else if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/api/conversations.kick" || params.Channel != "C1" || params.User != "U1" {
			t.Error("unexpected kick request")
		}
		return sdkRoutingResponse(r, `{"ok":true,"errors":{},"response_metadata":{"warnings":["missing_charset"]}}`), nil
	})
	client, err := api.NewClient(api.ClientOptions{AuthToken: fixtureToken, HTTPClient: &http.Client{Transport: transport}, NoThrottle: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.KickUserFromConversationContext(t.Context(), "C1", "U1"); err != nil || calls != 1 {
		t.Errorf("SDK kick: err=%v calls=%d", err, calls)
	}
	if err := client.CallWithContext(t.Context(), "conversations.kick", map[string]any{"channel": "C1", "user": "U1"}, nil); err != nil || calls != 2 {
		t.Errorf("generic kick: err=%v cumulative calls=%d", err, calls)
	}
}

func TestSDKRejectionPreservesHeadersAndScopes(t *testing.T) {
	transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		resp := sdkRoutingResponse(r, `{"ok":false,"error":"missing_scope","needed":"pins:read","provided":"emoji:read"}`)
		resp.Header.Set("X-OAuth-Scopes", "emoji:read")
		return resp, nil
	})
	var seen []string
	client := api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: &http.Client{Transport: transport}, NoThrottle: true},
		slackgo.OptionOnResponseHeaders(func(path string, h http.Header) { seen = append(seen, path+" "+h.Get("X-OAuth-Scopes")) }))
	auth, err := client.AuthTestContext(t.Context())
	if auth == nil || auth.Header.Get("X-OAuth-Scopes") != "emoji:read" {
		t.Error("lost auth response headers")
	}
	check := func(err error) {
		t.Helper()
		rejection, ok := errors.AsType[slackgo.SlackErrorResponse](err)
		if !ok || rejection.Err != "missing_scope" || rejection.Needed != "pins:read" || rejection.Provided != "emoji:read" {
			t.Errorf("lost structured scope diagnostics: %v", err)
		}
	}
	check(err)
	_, _, err = client.ListPinsContext(t.Context(), "C1")
	check(err)
	if !slices.Equal(seen, []string{"auth.test emoji:read", "pins.list emoji:read"}) {
		t.Errorf("response callbacks = %q", seen)
	}
}

func TestSDKManifestRejectionsRetainValidationErrors(t *testing.T) {
	for _, method := range []string{"create", "update", "validate"} {
		t.Run(method, func(t *testing.T) {
			calls := 0
			transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != "/api/apps.manifest."+method {
					t.Error("unexpected manifest method")
				}
				return sdkRoutingResponse(r, `{"ok":false,"error":"invalid_manifest","errors":[{"message":"Name is required","pointer":"/display_information/name"}]}`), nil
			})
			client := api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: &http.Client{Transport: transport}, NoThrottle: true})
			raw := json.RawMessage(`{}`)
			var response *slackgo.ManifestResponse
			var err error
			switch method {
			case "validate":
				response, err = client.ValidateManifestRawContext(t.Context(), raw, fixtureToken, "")
			case "create":
				response, err = client.CreateManifestRawContext(t.Context(), raw, fixtureToken)
			case "update":
				var update *slackgo.UpdateManifestResponse
				update, err = client.UpdateManifestRawContext(t.Context(), raw, fixtureToken, "A1")
				if update != nil {
					response = &update.ManifestResponse
				}
			}
			rejection, ok := errors.AsType[slackgo.SlackErrorResponse](err)
			if !ok || rejection.Err != "invalid_manifest" || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
			want := slackgo.ManifestValidationError{Message: "Name is required", Pointer: "/display_information/name"}
			if response == nil || len(response.Errors) != 1 || response.Errors[0] != want {
				t.Error("lost manifest error message or pointer")
			}
		})
	}
}

func TestSDKClientTimeoutAfterHeaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
			calls++
			reader, writer := io.Pipe()
			context.AfterFunc(r.Context(), func() { _ = writer.CloseWithError(r.Context().Err()) })
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: reader, Request: r}, nil
		})
		const timeout = 50 * time.Millisecond
		client := api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: &http.Client{Transport: transport, Timeout: timeout}, NoThrottle: true})
		start := time.Now()
		err := client.SetUserCustomStatusContext(t.Context(), "Busy", "", 0)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != timeout || calls != 1 {
			t.Fatalf("err=%v elapsed=%v calls=%d", err, time.Since(start), calls)
		}
	})
}
