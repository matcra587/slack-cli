package api_test

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/matcra587/slack-cli/api"
)

func TestCallRejectsContradictoryAcknowledgementWithoutReplacingCallerState(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	client, _ := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat.delete" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+fixtureToken {
			t.Error("mutation request changed its method, target or synthetic authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		body := `{"ok":true,"error":"missing_scope","marker":"unconfirmed"}`
		if calls.Add(1) > 1 {
			body = `{"ok":true,"marker":"confirmed"}`
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Error(err)
		}
	})
	params := map[string]any{"channel": "C_SYNTHETIC", "ts": "1746284582.123456"}
	result := map[string]any{"marker": "prior"}
	err := client.CallWithContext(t.Context(), "chat.delete", params, &result)
	var failure *api.Error
	if !errors.As(err, &failure) || failure.Code != "invalid_response" || failure.StatusCode != http.StatusOK {
		t.Fatalf("contradictory mutation acknowledgement did not fail as invalid_response: %v", err)
	}
	if calls.Load() != 1 || !reflect.DeepEqual(result, map[string]any{"marker": "prior"}) {
		t.Fatal("invalid acknowledgement replayed the mutation or replaced caller state")
	}
	if err := client.CallWithContext(t.Context(), "chat.delete", params, &result); err != nil || calls.Load() != 2 || result["marker"] != "confirmed" {
		t.Fatalf("explicit caller recovery failed: %v", err)
	}
}

func TestCallRejectsAmbiguousAcknowledgementsAcrossCatalog(t *testing.T) {
	var calls int
	transport := sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		return sdkRoutingResponse(r, `{"ok":false,"ok":true,"marker":"unconfirmed"}`), nil
	})
	client, err := api.NewClient(api.ClientOptions{AuthToken: fixtureToken, HTTPClient: &http.Client{Transport: transport}, NoThrottle: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range api.Methods() {
		if method.UnsupportedReason != "" || method.Deprecated {
			continue
		}
		t.Run(method.Name, func(t *testing.T) {
			params := make(map[string]any)
			if method.Name == "blocks.validate" {
				params["blocks"] = `[{"type":"divider"}]`
			}
			for _, name := range method.Required {
				params[name] = "fixture"
			}
			prior := map[string]any{"marker": "prior"}
			before := calls
			err := client.CallWithContext(t.Context(), method.Name, params, &prior)
			failure, ok := errors.AsType[*api.Error](err)
			if !ok || failure.Code != "invalid_response" || failure.StatusCode != 200 || calls != before+1 || prior["marker"] != "prior" {
				t.Fatalf("ambiguous reply changed state or request count: calls=%d err=%v", calls-before, err)
			}
		})
	}
}
