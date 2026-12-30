//go:build integration

package integration_test

import (
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryLookupMessagesCombinedSearch(t *testing.T) {
	binary := buildSlackBinary(t)
	const message = `{"ts":"1746284582.123456","text":"Review complete","channel":{"id":"C1","name":"release"}}`
	const file = `{"id":"F1","name":"review.pdf","title":"Review notes","size":123,"filetype":"pdf","url_private":"https://example.test/private","unreviewed":"canary"}`
	const messages = `"messages":{"matches":[` + message + `],"paging":{"page":1,"pages":1}}`
	const files = `"files":{"matches":[` + file + `],"pagination":{"page":1,"page_count":1}}`
	const noMessages = `"messages":{"matches":[],"pagination":{"page":1,"page_count":0}}`
	const noFiles = `"files":{"matches":[],"paging":{"page":1,"pages":0}}`
	for _, tc := range []struct {
		name, cursor, body, next string
		messages, files          int
	}{
		{"both", "", messages + "," + files, "", 1, 1},
		{"short", "", messages + "," + files, "", 1, 1},
		{"last page", "100", noMessages + `,"files":{"matches":[` + file + `],"paging":{"page":100,"pages":100}}`, "", 0, 1},
		{"truncated", "100", messages + `,"files":{"matches":[` + file + `],"paging":{"page":100,"pages":101}}`, "", 0, 1},
		{"empty", "", noMessages + "," + noFiles, "", 0, 0},
		{"files only", "", noMessages + "," + files, "", 0, 1},
		{"messages only", "", messages + "," + noFiles, "", 1, 0},
		{"more files", "", messages + `,"files":{"matches":[` + file + `],"paging":{"page":1,"pages":2}}`, "2", 1, 1},
		{"repeat message", "2", messages + `,"files":{"matches":[` + file + `],"paging":{"page":2,"pages":2}}`, "", 0, 1},
		{"repeat file", "2", files + `,"messages":{"matches":[` + message + `],"pagination":{"page":2,"page_count":3}}`, "3", 1, 0},
		{"empty exhausted", "2", noMessages + `,"files":{"matches":[` + file + `],"paging":{"page":2,"pages":2}}`, "", 0, 1},
	} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
					"search.all": func(testutil.SlackRequest) testutil.SlackResponse {
						return testutil.JSONResponse(`{"ok":true,` + tc.body + "}")
					},
				})
				selector := "--include-files"
				if tc.name == "short" {
					selector = "-f"
				}
				out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", selector, "--full", "--no-throttle", "--max-items=5", "--cursor="+tc.cursor, "--output="+mode, "--color=never")
				truncated := tc.name == "truncated"
				if err != nil || (diag != "") != (truncated && mode == "human") || strings.Contains(out, "private") || strings.Contains(out, "canary") {
					t.Fatalf("unexpected result: %v %s %s", err, out, diag)
				}
				want := url.Values{"token": {"xoxb-test"}, "query": {"review"}, "count": {"5"}}
				if tc.cursor != "" {
					want.Set("page", tc.cursor)
				}
				requests := server.Requests("search.all")
				if len(requests) != 1 || requests[0].Method != "POST" || !reflect.DeepEqual(requests[0].Form, want) || len(server.Requests("search.messages")) != 0 {
					t.Fatalf("unexpected request: %+v", requests)
				}
				if mode == "human" {
					if truncated && (!strings.Contains(diag, "page 100") || !strings.Contains(out, "has_more=true")) {
						t.Fatal("missing truncation warning")
					}
					if strings.Count(out, "Review complete") != tc.messages || strings.Count(out, "review.pdf") != tc.files || strings.Contains(out, "next_cursor=") != (tc.next != "") {
						t.Fatalf("unexpected human result: %s", out)
					}
					return
				}
				var frame struct {
					OK   bool
					Data json.RawMessage
				}
				data := []byte(out)
				if mode == "json" {
					if json.Unmarshal(data, &frame) != nil || !frame.OK {
						t.Fatal("invalid envelope")
					}
					data = frame.Data
				}
				var result struct {
					Truncated bool
					Matches   []struct{ Text string }
					Files     []struct {
						ID, Name, Title, Filetype string
						Size                      int
					}
					Pagination struct {
						Next  string `json:"next_cursor"`
						More  bool   `json:"has_more"`
						Items int    `json:"items_returned"`
					}
				}
				if json.Unmarshal(data, &result) != nil || result.Matches == nil || result.Files == nil || len(result.Matches) != tc.messages || len(result.Files) != tc.files {
					t.Fatalf("unexpected combined data: %s", out)
				}
				if strings.Contains(out, `"next_cursor":`) != (tc.next != "") || result.Pagination.Next != tc.next || result.Truncated != truncated || result.Pagination.More != (tc.next != "" || truncated) || result.Pagination.Items != tc.messages+tc.files {
					t.Fatalf("unexpected combined data: %s", out)
				}
				if tc.files > 0 {
					f := result.Files[0]
					if f.ID != "F1" || f.Name != "review.pdf" || f.Title != "Review notes" || f.Filetype != "pdf" || f.Size != 123 {
						t.Fatalf("incomplete file: %+v", f)
					}
				}
				if tc.messages > 0 && result.Matches[0].Text != "Review complete" {
					t.Fatal("lost message")
				}
			})
		}
	}
}

func TestBinaryLookupMessagesCombinedSearchRejectsInvalid(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, flag := range []string{"--cursor=101", "--max-items=-1", "--include-files=maybe", "-f=maybe"} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(flag+"/"+mode, func(t *testing.T) {
				server := testutil.NewSlackServer(t, nil)
				out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", "--include-files", "--output="+mode, flag)
				if exitCode(err) != 4 || len(server.Requests("auth.test")) != 0 || len(server.Requests("search.all")) != 0 {
					t.Fatalf("invalid combined search: %s %s", out, diag)
				}
				if mode == "human" {
					if out != "" || !strings.Contains(diag, "validation_error") {
						t.Fatal("wrong human validation result")
					}
					return
				}
				assertSearchFlagResult(t, mode, 4, "review", false, "", out, diag)
			})
		}
	}
	for _, tc := range []struct{ name, body string }{
		{"permission", `{"ok":false,"error":"missing_scope","needed":"search:read"}`},
		{"zero pages with messages", `{"ok":true,"messages":{"matches":[{"ts":"1746284582.123456","text":"Review"}],"paging":{"page":1,"pages":0}},"files":{"matches":[{"id":"F1"}],"paging":{"page":2,"pages":2}}}`},
		{"zero pages with files", `{"ok":true,"messages":{"matches":[],"paging":{"page":2,"pages":2}},"files":{"matches":[{"id":"F1"}],"pagination":{"page":1,"page_count":0}}}`},
		{"missing files", `{"ok":true,"messages":{"matches":[],"paging":{"page":1,"pages":0}}}`},
		{"missing id", `{"ok":true,"messages":{"matches":[],"paging":{"page":1,"pages":0}},"files":{"matches":[{}],"paging":{"page":1,"pages":1}}}`},
		{"wrong bounds", `{"ok":true,"messages":{"matches":[],"paging":{"page":1,"pages":0}},"files":{"matches":[],"paging":{"page":2,"pages":2}}}`},
	} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
					"search.all": func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(tc.body) },
				})
				cursor := "1"
				if strings.HasPrefix(tc.name, "zero pages") {
					cursor = "2"
				}
				out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", "--include-files", "--no-throttle", "--output="+mode, "--cursor="+cursor)
				code := 5
				if tc.name == "permission" {
					code = 1
				}
				if exitCode(err) != code || len(server.Requests("search.all")) != 1 || len(server.Requests("search.messages")) != 0 {
					t.Fatalf("invalid response accepted or retried: %s %s", out, diag)
				}
				assertSlackFailure(t, out, diag, mode, "lookup.messages", code)
			})
		}
	}
}

func TestBinaryLookupMessagesCombinedSearchDisabled(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, flag := range []string{"--include-files=false", "-f=false"} {
		t.Run(flag, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"search.messages": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"messages":{"matches":[],"paging":{"page":1,"pages":0}}}`)
				},
			})
			out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", "--output=json", "--no-throttle", flag)
			if err != nil || len(server.Requests("search.messages")) != 1 || len(server.Requests("search.all")) != 0 || strings.Contains(out, `"files":`) {
				t.Fatalf("unexpected route: %s %s", out, diag)
			}
			var frame struct {
				OK   bool
				Data struct{ Matches []json.RawMessage }
			}
			if diag != "" || json.Unmarshal([]byte(out), &frame) != nil || !frame.OK || frame.Data.Matches == nil || len(frame.Data.Matches) != 0 {
				t.Fatalf("wrong message-only result: %s %s", out, diag)
			}
		})
	}
}
