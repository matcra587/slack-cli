package api_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestMaxPagesLimitsAndPaginationOptIn(t *testing.T) {
	for _, tc := range []struct {
		flag     string
		paginate bool
		invalid  bool
	}{
		{"--max-pages=0", true, true},
		{"-N=1001", true, true},
		{"--max-pages=1001", false, true},
		{"-N=1", true, false},
		{"--max-pages=1000", true, false},
		{"--max-pages=1000", false, false},
	} {
		t.Run(fmt.Sprintf("%s/paginate=%t", tc.flag, tc.paginate), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requests.Add(1)
				if req.URL.Query().Has("max-pages") || req.URL.Query().Has("max_pages") {
					t.Error("page limit reached Slack as a parameter")
				}
				cursor := ""
				if !tc.paginate {
					cursor = "unused"
				}
				_, _ = fmt.Fprintf(w, `{"ok":true,"channels":[],"response_metadata":{"next_cursor":%q}}`, cursor)
			}))
			defer server.Close()
			args := []string{"api", "call", "conversations.list", tc.flag}
			if tc.paginate {
				args = append(args, "--paginate")
			}
			if tc.invalid {
				result, stderr, err := run(t, server.URL+"/", "", noCredentials(t), args...)
				failure, ok := errors.AsType[output.CommandError](err)
				if !ok || failure.CLIError.ExitCode != 4 || result["ok"] != false || stderr != "" || requests.Load() != 0 {
					t.Fatalf("expected a local validation failure: %v", err)
				}
				return
			}
			result, stderr, err := run(t, server.URL+"/", "", nil, args...)
			if err != nil || result["ok"] != true || stderr != "" || requests.Load() != 1 {
				t.Fatalf("expected one request: %v", err)
			}
			data := result["data"].(map[string]any)
			if tc.paginate && (data["complete"] != true || data["completed_pages"] != float64(1)) ||
				!tc.paginate && (data["response"] == nil || data["pages"] != nil) {
				t.Fatal("page limit changed the selected response shape")
			}
		})
	}
}

func TestCursorPaginationBoundsResumeAndEmptyResults(t *testing.T) {
	for _, maxPages := range []int{1, 3} {
		t.Run(fmt.Sprint(maxPages), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				n := requests.Add(1)
				cursor := req.URL.Query().Get("cursor")
				if n == 1 && cursor != "" || n == 2 && cursor != "cursor-2" {
					t.Errorf("wrong cursor: %q", cursor)
				}
				if n == 1 {
					_, _ = io.WriteString(w, `{"ok":true,"channels":[],"response_metadata":{"next_cursor":"cursor-2"}}`)
				} else {
					_, _ = io.WriteString(w, `{"ok":true,"channels":[],"response_metadata":{"next_cursor":""}}`)
				}
			}))
			defer server.Close()
			result, _, err := run(t, server.URL+"/", "", nil, "api", "call", "conversations.list", "--paginate", fmt.Sprintf("--max-pages=%d", maxPages))
			if err != nil || result["ok"] != true {
				t.Fatalf("pagination failed: %#v %v", result, err)
			}
			data := result["data"].(map[string]any)
			want := float64(2)
			if maxPages == 1 {
				want = 1
				if data["next_cursor"] != "cursor-2" || data["complete"] != false {
					t.Fatal("bounded result lost resume cursor")
				}
			} else if data["complete"] != true {
				t.Fatal("did not complete")
			}
			if data["completed_pages"] != want || float64(requests.Load()) != want || len(data["pages"].([]any)) != int(want) {
				t.Fatalf("wrong page counts: %#v", data)
			}
		})
	}
}

func TestPagePaginationUsesNativeBoundsAndPreservesInitialPage(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := requests.Add(1)
		want := fmt.Sprint(n + 1)
		if req.URL.Query().Get("page") != want || req.URL.Query().Get("count") != "2" {
			t.Errorf("wrong page arguments: %v", req.URL.Query())
		}
		_, _ = fmt.Fprintf(w, `{"ok":true,"files":[],"paging":{"page":%d,"count":2,"total":6}}`, n+1)
	}))
	defer server.Close()
	result, _, err := run(t, server.URL+"/", "", nil, "api", "call", "files.list", "--paginate", "--field", "page=2", "--field", "count=2")
	if err != nil || result["ok"] != true || requests.Load() != 2 {
		t.Fatalf("page pagination failed: %#v %v requests=%d", result, err, requests.Load())
	}
	data := result["data"].(map[string]any)
	if data["complete"] != true || data["next_page"] != nil {
		t.Fatalf("incorrect final page: %#v", data)
	}
}

func TestCursorInitialAndTruncatedResponseValidation(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		t.Run(fmt.Sprint(truncated), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if truncated {
					_, _ = io.WriteString(w, `{"ok":true,"channels":[],"has_more":true}`)
					return
				}
				if req.URL.Query().Get("cursor") != "*" {
					t.Errorf("search missing documented initialcursor: %v", req.URL.Query())
				}
				_, _ = io.WriteString(w, `{"ok":true,"messages":{"matches":[],"pagination":{"next_cursor":""}}}`)
			}))
			defer server.Close()
			method := "search.messages"
			args := []string{"--field", "query=fixture"}
			if truncated {
				method = "conversations.list"
				args = nil
			}
			result, _, err := run(t, server.URL+"/", "", nil, append([]string{"api", "call", method, "--paginate"}, args...)...)
			if truncated {
				if err == nil || result["ok"] != false {
					t.Fatal("truncated pagination reported complete")
				}
				return
			}
			if err != nil || result["ok"] != true {
				t.Fatalf("initial cursor failed: %#v %v", result, err)
			}
		})
	}
}

func TestPaginationFailureAndRepeatedCursorNeverReportPartialSuccess(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		t.Run(fmt.Sprint(repeat), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n := requests.Add(1)
				if n == 1 || repeat {
					_, _ = io.WriteString(w, `{"ok":true,"channels":[],"response_metadata":{"next_cursor":"cursor-2"}}`)
				} else {
					_, _ = io.WriteString(w, `{"ok":false,"error":"no_permission"}`)
				}
			}))
			defer server.Close()
			result, _, err := run(t, server.URL+"/", "", nil, "api", "call", "conversations.list", "--paginate")
			if err == nil || result["ok"] != false || result["data"] != nil || requests.Load() != 2 {
				t.Fatalf("partial success or replay: %#v %v requests=%d", result, err, requests.Load())
			}
			details := result["errors"].([]any)[0].(map[string]any)["details"].(map[string]any)
			if details["next_cursor"] != "cursor-2" || details["completed_pages"] == nil {
				t.Fatalf("missing resume details: %#v", result)
			}
		})
	}
}

func TestInputFailuresDoNotCallSlackOrExposeCredentials(t *testing.T) {
	for _, input := range []string{`[]`, `null`, `{`, `{} {}`, `{"token":"fixture-secret"}`, `{"channel":"C1","metadata":{"authorization":"fixture-secret"}}`, `{"channel":"C1","metadata":{"apiKey":"fixture-secret"}}`, `{}` + strings.Repeat(" ", 4<<20)} {
		result, stderr, err := run(t, "", input, noCredentials(t), "api", "call", "chat.postMessage", "--input=-", "--dry-run")
		if err == nil || result["ok"] != false || strings.Contains(fmt.Sprint(result)+stderr+err.Error(), "fixture-secret") {
			t.Fatalf("unsafe input result: %#v %s %v", result, stderr, err)
		}
	}
	for _, field := range []string{"token=fixture-secret", "=value", "missing-equals"} {
		result, stderr, err := run(t, "", "", noCredentials(t), "api", "call", "chat.postMessage", "--dry-run", "--field", field)
		if err == nil || result["ok"] != false || strings.Contains(fmt.Sprint(result)+stderr+err.Error(), "fixture-secret") {
			t.Fatal("unsafe field")
		}
	}
}

func TestMalformedPaginationNeverClaimsCompletion(t *testing.T) {
	for _, fixture := range []struct{ method, body string }{
		{"conversations.list", `{"ok":true,"response_metadata":{"next_cursor":123}}`},
		{"conversations.list", `{"ok":true,"response_metadata":[]}`},
		{"conversations.list", `{"ok":true,"has_more":true}`},
		{"conversations.list", `{"ok":true,"has_more":true,"response_metadata":{"next_cursor":null}}`},
		{"conversations.list", `{"ok":true,"next_cursor":"next","response_metadata":{"next_cursor":null}}`},
		{"files.list", `{"ok":true,"paging":{"page":1}}`},
		{"files.list", `{"ok":true,"paging":{"page":1,"pages":1.5}}`},
		{"files.list", `{"ok":true,"paging":{"page":1.5,"pages":3}}`},
		{"files.list", `{"ok":true,"paging":{"page":1,"pages":1e100}}`},
		{"files.list", `{"ok":true,"paging":{"page":3,"pages":2}}`},
		{"files.list", `{"ok":true,"paging":{"page":1,"count":0,"total":10}}`},
	} {
		t.Run(fixture.body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, fixture.body) }))
			defer server.Close()
			result, _, err := run(t, server.URL+"/", "", nil, "api", "call", fixture.method, "--paginate")
			if err == nil || result["ok"] != false || result["data"] != nil {
				t.Fatalf("malformed pagination reported success: %#v %v", result, err)
			}
		})
	}
}

func TestFailedRequestRemovesOnlyItsNewOutputFileAndRecovers(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"ok":false,"error":"no_permission"}`)
		} else {
			_, _ = io.WriteString(w, `{"ok":true,"user":{"id":"U1"}}`)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "output.json")
	args := []string{"api", "call", "users.info", "--field", "user=U1", "--output-file", path}
	result, _, err := run(t, server.URL+"/", "", nil, args...)
	if err == nil || result["ok"] != false {
		t.Fatal("expected permission failure")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed response left output: %v", err)
	}
	result, _, err = run(t, server.URL+"/", "", nil, args...)
	if err != nil || result["ok"] != true || requests.Load() != 2 {
		t.Fatalf("recovery failed: %#v %v", result, err)
	}
}

func TestConflictingPaginationNeverClaimsCompletion(t *testing.T) {
	for _, tc := range []struct{ name, method, body string }{
		{"cursor missing on earlier page", "search.messages", `{"ok":true,"messages":{"pagination":{"page":1,"page_count":2,"next_cursor":null}}}`},
		{"cursor missing with more results", "conversations.list", `{"ok":true,"response_metadata":{"has_more":true,"next_cursor":null}}`},
		{"nested empty and top level cursor", "search.messages", `{"ok":true,"next_cursor":"next","messages":{"pagination":{"next_cursor":""}}}`},
		{"inconsistent collections", "search.all", `{"ok":true,"messages":{"paging":{"page":1,"pages":1},"pagination":{"page":1,"page_count":2}},"files":{"paging":{"page":1,"pages":1}}}`},
		{"invalid more marker", "conversations.list", `{"ok":true,"response_metadata":{"has_more":"true","next_cursor":null}}`},
		{"invalid totals", "files.list", `{"ok":true,"paging":{"page":1,"pages":[],"page_count":[]}}`},
		{"inconsistent totals", "files.list", `{"ok":true,"paging":{"page":1,"pages":1,"page_count":2}}`},
		{"inconsistent current page", "files.list", `{"ok":true,"paging":{"page":1,"pages":2},"pagination":{"page":2,"page_count":2}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{tc.method: func(testutil.SlackRequest) testutil.SlackResponse {
				return testutil.JSONResponse(tc.body)
			}})
			args := []string{"api", "call", tc.method, "--paginate", "--max-pages=1"}
			if strings.HasPrefix(tc.method, "search.") {
				args = append(args, "--field=query=fixture")
			}
			result, _, err := run(t, server.BaseURL(), "", nil, args...)
			if err == nil || result["ok"] != false || result["data"] != nil || len(server.Requests(tc.method)) != 1 {
				t.Fatalf("requests=%d result=%v err=%v", len(server.Requests(tc.method)), result, err)
			}
		})
	}
}

func TestPaginationTracksEveryCollectionAndScheme(t *testing.T) {
	const first = `{"matches":[{}],"paging":{"page":1,"pages":2}}`
	const last = `{"matches":[{}],"paging":{"page":2,"pages":2}}`
	const short = `{"matches":[],"paging":{"page":1,"pages":1}}`
	const empty = `{"matches":[],"pagination":{"page":1,"page_count":0}}`
	both := func(messages, files string) string {
		return `{"ok":true,"messages":` + messages + `,"files":` + files + `}`
	}
	for _, tc := range []struct {
		name, method    string
		fields, replies []string
	}{
		{"consistent metadata", "search.all", []string{"query=review"}, []string{both(`{"paging":{"page":1,"pages":1},"pagination":{"page":1,"page_count":1}}`, short)}},
		{"cursor with bounds", "search.messages", []string{"query=review"}, []string{`{"ok":true,"messages":{"pagination":{"page":1,"page_count":2,"next_cursor":"next"}}}`, `{"ok":true,"messages":{"pagination":{"page":2,"page_count":2,"next_cursor":null}}}`}},
		{"more files", "search.all", []string{"query=review"}, []string{both(short, first), both(short, last)}},
		{"more messages", "search.all", []string{"query=review"}, []string{both(first, empty), both(last, empty)}},
		{"classic", "team.accessLogs", []string{"count=1"}, []string{`{"ok":true,"paging":{"page":1,"pages":2}}`, `{"ok":true,"paging":{"page":2,"pages":2}}`}},
		{"cursor", "team.accessLogs", []string{"limit=1"}, []string{`{"ok":true,"response_metadata":{"next_cursor":"next"}}`, `{"ok":true,"response_metadata":{"next_cursor":null}}`}},
		{"null cursor", "conversations.list", nil, []string{`{"ok":true,"channels":[],"response_metadata":{"next_cursor":null}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{tc.method: func(r testutil.SlackRequest) testutil.SlackResponse {
				i := int(n.Add(1)) - 1
				if i >= len(tc.replies) {
					t.Error("retried a terminal page")
					return testutil.JSONResponse(`{"ok":false,"error":"unexpected"}`)
				}
				for _, field := range tc.fields {
					key, value, _ := strings.Cut(field, "=")
					if r.Form.Get(key) != value {
						t.Error("lost filter")
					}
				}
				cursor := tc.name == "cursor" || tc.method == "search.messages"
				if i == 1 && ((cursor && r.Form.Get("cursor") != "next") || (!cursor && r.Form.Get("page") != "2")) {
					t.Error("wrong continuation")
				}
				return testutil.JSONResponse(tc.replies[i])
			}})
			args := []string{"api", "call", tc.method, "--paginate", "--max-pages=3"}
			for _, field := range tc.fields {
				args = append(args, "--field="+field)
			}
			result, _, err := run(t, server.BaseURL(), "", nil, args...)
			data, _ := result["data"].(map[string]any)
			if err != nil || data["complete"] != true || data["completed_pages"] != float64(len(tc.replies)) || int(n.Load()) != len(tc.replies) {
				t.Fatalf("incomplete traversal: requests=%d, result=%v, err=%v", n.Load(), result, err)
			}
		})
	}
}

func TestAccessLogPaginationRejectsMixedSchemesBeforeAuth(t *testing.T) {
	for _, classic := range []string{"page=2", "count=2"} {
		for _, cursor := range []string{"limit=1", "cursor=next"} {
			t.Run(classic+"/"+cursor, func(t *testing.T) {
				result, stderr, err := run(t, "", "", noCredentials(t), "api", "call", "team.accessLogs", "--paginate", "--field="+classic, "--field="+cursor)
				failure, ok := errors.AsType[output.CommandError](err)
				if !ok || failure.CLIError.ExitCode != 4 || !strings.Contains(err.Error(), "either limit and cursor or count and page") || result["ok"] != false || stderr != "" {
					t.Fatalf("mixed pagination: %v %s", err, stderr)
				}
			})
		}
	}
}
