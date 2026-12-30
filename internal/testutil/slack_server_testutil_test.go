package testutil_test

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestSlackServerRoutesAPIRequestsAndRecordsFormValues(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"chat.postMessage": func(req testutil.SlackRequest) testutil.SlackResponse {
			if got := req.Form.Get("channel"); got != "C123" {
				t.Fatalf("channel = %q, want C123", got)
			}
			return testutil.JSONResponse(`{"ok":true,"ts":"1746284582.123456"}`)
		},
	})
	resp, err := http.PostForm(server.BaseURL()+"/api/chat.postMessage", url.Values{
		"channel": []string{"C123"},
	})
	if err != nil {
		t.Fatalf("PostForm returned error: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	requests := server.Requests("chat.postMessage")
	if len(requests) != 1 {
		t.Fatalf("recorded requests = %d, want 1", len(requests))
	}
	if got := requests[0].Path; got != "/api/chat.postMessage" {
		t.Fatalf("recorded path = %q, want /api/chat.postMessage", got)
	}
}

func TestFakeKeychainStoresRetrievesAndDeletesSecrets(t *testing.T) {
	keychain := testutil.NewFakeKeychain()

	if err := keychain.Set("slack-cli", "default", "xoxb-test"); err != nil {
		t.Fatalf("Set returned error: %v", err)
	}
	got, err := keychain.Get("slack-cli", "default")
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if got != "xoxb-test" {
		t.Fatalf("secret = %q, want xoxb-test", got)
	}

	if err := keychain.Delete("slack-cli", "default"); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	if _, err := keychain.Get("slack-cli", "default"); !errors.Is(err, testutil.ErrSecretNotFound) {
		t.Fatalf("Get after Delete error = %v, want ErrSecretNotFound", err)
	}
}

func TestSlackServerBoundsMultipartBeforeRecording(t *testing.T) {
	const limit = 8 << 20
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"upload": func(req testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true}`)
		},
	})
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	if err := writer.WriteField("channel", "C1"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", "summary.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "Release review"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ size, want int }{
		{limit + 1, http.StatusRequestEntityTooLarge}, {limit, http.StatusOK},
	} {
		body := io.MultiReader(bytes.NewReader(form.Bytes()), strings.NewReader(strings.Repeat(" ", tc.size-form.Len())))
		resp, err := http.Post(server.BaseURL()+"/api/upload?source=cli", writer.FormDataContentType(), body)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.want {
			t.Errorf("request size %d returned %d, want %d", tc.size, resp.StatusCode, tc.want)
		}
	}
	got := server.Requests("upload")
	if len(got) != 1 || len(got[0].Body) != limit || got[0].Form.Get("channel") != "C1" {
		t.Fatal("expected only the valid multipart request with its parsed form")
	}
	if got[0].Form.Get("source") != "cli" || got[0].Form.Has("file") || !bytes.HasPrefix(got[0].Body, form.Bytes()) {
		t.Fatal("multipart parsing changed the query, file fields or raw bytes")
	}
}
