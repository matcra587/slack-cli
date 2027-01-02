package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestOAuthCallbackCompletesDuringShutdown(t *testing.T) {
	for _, tt := range []struct {
		name, query, title string
		status             int
	}{
		{"approved", "code=accepted", "Authorisation successful", http.StatusOK},
		{"denied", "error=denied", "Slack OAuth failed", http.StatusBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				results := make(chan oauthCallbackResult, 1)
				callback := oauthCallbackHandler("expected", "/callback", results)
				release := make(chan struct{})
				server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					callback.ServeHTTP(w, r)
					<-release
				}))
				client := server.Client()
				var wg sync.WaitGroup
				wg.Go(func() {
					resp, err := client.Get(server.URL + "/callback?state=expected&" + tt.query)
					if err != nil {
						t.Errorf("browser callback failed: %v", err)
						return
					}
					defer func() { _ = resp.Body.Close() }()
					body, err := io.ReadAll(resp.Body)
					if err != nil || resp.StatusCode != tt.status || !strings.Contains(string(body), tt.title) || !strings.HasSuffix(string(body), "</html>") {
						t.Errorf("incomplete callback response: status=%d, bytes=%d, err=%v", resp.StatusCode, len(body), err)
					}
				})
				<-results
				wg.Go(func() { shutdownOAuthCallbackServer(t.Context(), server.Config) })
				// Hold net/http's final response flush until shutdown is in progress.
				synctest.Wait()
				close(release)
				wg.Wait()
			})
		})
	}
}

func TestOAuthCallbackShutdownBoundsStalledRequests(t *testing.T) {
	for _, tt := range []struct {
		name           string
		deadline, want time.Duration
	}{
		{"caller canceled", 2 * time.Second, 0},
		{"caller deadline", 100 * time.Millisecond, 100 * time.Millisecond},
		{"shutdown limit", 2 * time.Second, time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				entered := make(chan struct{})
				server := httptest.NewTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					close(entered)
					<-r.Context().Done()
				}))
				client := server.Client()
				var wg sync.WaitGroup
				wg.Go(func() {
					resp, err := client.Get(server.URL)
					if err == nil {
						_ = resp.Body.Close()
						t.Error("stalled request completed successfully")
					}
				})
				<-entered
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), tt.deadline)
				defer cancel()
				if tt.want == 0 {
					cancel()
				}
				shutdownOAuthCallbackServer(ctx, server.Config)
				wg.Wait()
				if elapsed := time.Since(start); elapsed != tt.want {
					t.Errorf("shutdown took %v, want %v", elapsed, tt.want)
				}
			})
		})
	}
}

func TestOAuthCallbackRejectsInvalidRequestsAndRecovers(t *testing.T) {
	for _, tt := range []struct {
		name, method, target string
		status               int
	}{
		{"wrong path", "GET", "/other?state=expected&code=private-code", 404},
		{"wrong method", "POST", "/callback?state=expected&code=private-code", 405},
		{"missing state", "GET", "/callback?code=private-code", 400},
		{"wrong state with code", "GET", "/callback?state=wrong&code=private-code", 400},
		{"wrong state with error", "GET", "/callback?state=wrong&error=private-error", 400},
		{"duplicate state", "GET", "/callback?state=expected&state=wrong&code=private-code", 400},
		{"missing code", "GET", "/callback?state=expected", 400},
		{"duplicate code", "GET", "/callback?state=expected&code=private-code&code=other", 400},
		{"duplicate error", "GET", "/callback?state=expected&error=private-error&error=other", 400},
		{"code and error", "GET", "/callback?state=expected&code=private-code&error=private-error", 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			results := make(chan oauthCallbackResult, 1)
			handler := oauthCallbackHandler("expected", "/callback", results)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, http.NoBody))
			if rec.Code != tt.status {
				t.Fatalf("invalid callback status=%d, want %d", rec.Code, tt.status)
			}
			if tt.status == 405 && rec.Header().Get("Allow") != "GET" {
				t.Error("method rejection must advertise GET")
			}
			if strings.Contains(rec.Body.String(), "private-") {
				t.Error("callback reflected sensitive query data")
			}
			select {
			case <-results:
				t.Fatal("invalid callback terminated or supplied a code to login")
			default:
			}
			recovery := httptest.NewRecorder()
			handler.ServeHTTP(recovery, httptest.NewRequest("GET", "/callback?state=expected&code=recovery-code", http.NoBody))
			for _, response := range []*httptest.ResponseRecorder{rec, recovery} {
				if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Referrer-Policy") != "no-referrer" {
					t.Error("callback response missing cache or referrer protection")
				}
			}
			select {
			case result := <-results:
				if recovery.Code != 200 || result.Err != nil || result.Code != "recovery-code" {
					t.Fatal("valid callback did not recover rejected request")
				}
			default:
				t.Fatal("valid callback did not reach login")
			}
		})
	}
}

func TestOAuthCallbackDenialDoesNotExposeRemoteText(t *testing.T) {
	results := make(chan oauthCallbackResult, 1)
	rec := httptest.NewRecorder()
	oauthCallbackHandler("expected", "/callback", results).ServeHTTP(rec,
		httptest.NewRequest("GET", "/callback?state=expected&error=private-error", http.NoBody))
	select {
	case result := <-results:
		if rec.Code != 400 || result.Err == nil || result.Code != "" {
			t.Fatal("valid denial did not fail authorization")
		}
		if strings.Contains(rec.Body.String()+result.Err.Error(), "private-error") {
			t.Fatal("OAuth denial exposed untrusted remote text")
		}
	default:
		t.Fatal("valid denial did not reach login")
	}
}
