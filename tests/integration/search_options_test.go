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

func TestBinarySearchOptions(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct {
		name, mode, color, options, form string
	}{
		{"timestamp", "json", "always", "--sort=timestamp", "sort=timestamp"},
		{"ascending", "compact", "always", "--sort-dir=asc", "sort_dir=asc"},
		{"defaults", "json", "never", "--sort=score --sort-dir=desc", ""},
		{"forced color pipe", "human", "always", "", ""},
		{"plain", "human", "never", "--full", ""},
		{"all", "json", "always", "--sort=timestamp --sort-dir=asc --full", "sort=timestamp&sort_dir=asc"},
		{"short", "human", "never", "-s timestamp -d asc", "sort=timestamp&sort_dir=asc"},
		{"compact", "compact", "always", "", ""},
		{"blocks plain", "human", "never", "", ""},
		{"blocks forced color pipe", "human", "always", "", ""},
		{"blocks json", "json", "never", "", ""},
		{"blocks compact", "compact", "never", "", ""},
		{"page cap", "json", "never", "--sort=timestamp --sort-dir=desc", "sort=timestamp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, err := url.ParseQuery(tc.form)
			if err != nil {
				t.Fatal(err)
			}
			want.Set("query", "review")
			want.Set("token", "xoxb-test")
			want.Set("count", "5")
			page, pages, next := "2", "3", "3"
			if tc.name == "page cap" {
				page, pages, next = "100", "101", ""
			}
			want.Set("page", page)
			text := "Ship review today"
			match := `"text":"` + text + `"`
			if strings.HasPrefix(tc.name, "blocks ") {
				match = `"text":"","blocks":[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"` + text + `"}]}]}]`
			}
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"search.messages": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"messages":{"matches":[{"ts":"1746284582.123456",` + match + `}],"pagination":{"page":` + page + `,"page_count":` + pages + `}}}`)
				},
			})
			args := []string{"lookup", "messages", "--query=review", "--cursor=" + page, "--max-items=5", "--no-throttle", "--output=" + tc.mode, "--color=" + tc.color}
			out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", append(args, strings.Fields(tc.options)...)...)
			if err != nil || diag != "" {
				t.Fatalf("search failed: %v %s %s", err, out, diag)
			}
			requests := server.Requests("search.messages")
			if len(requests) != 1 || requests[0].Method != "POST" || !reflect.DeepEqual(requests[0].Form, want) {
				t.Fatalf("unexpected search request: %+v", requests)
			}
			if strings.ContainsAny(out, "\ue000\ue001") || (tc.mode != "human" && strings.Contains(out, "\x1b")) {
				t.Fatal("leaked highlight markers")
			}
			if tc.mode == "human" {
				if !strings.Contains(out, "Ship review today") || tc.color == "never" && strings.Contains(out, "\x1b") {
					t.Fatalf("unexpected piped text: %q", out)
				}
				return
			}
			var result struct {
				Truncated  bool
				Matches    []struct{ Text string }
				Pagination struct {
					Next string `json:"next_cursor"`
					More bool   `json:"has_more"`
				}
			}
			var frame struct {
				OK   bool
				Data json.RawMessage
			}
			data := []byte(out)
			if tc.mode == "json" {
				if json.Unmarshal(data, &frame) != nil || !frame.OK {
					t.Fatal("invalid search envelope")
				}
				data = frame.Data
			}
			if json.Unmarshal(data, &result) != nil || len(result.Matches) != 1 || result.Matches[0].Text != "Ship review today" || result.Pagination.Next != next || result.Truncated != (page == "100") || !result.Pagination.More || (next == "" && strings.Contains(out, `"next_cursor":`)) {
				t.Fatalf("unexpected machine result: %s", out)
			}
		})
	}
}

func TestBinarySearchOptionsRejectInvalid(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, flag := range []string{"--sort=", "--sort=recent", "--sort-dir=ascending", "--sort-dir= ", "--highlight", "-H", "--highlight=false"} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(flag+"/"+mode, func(t *testing.T) {
				server := testutil.NewSlackServer(t, nil)
				out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", "--output="+mode, flag)
				if exitCode(err) != 4 || len(server.Requests("auth.test")) != 0 || len(server.Requests("search.messages")) != 0 {
					t.Fatalf("invalid options reached Slack or returned wrong exit: %s %s", out, diag)
				}
				if mode == "human" {
					if out != "" || !strings.Contains(diag, "validation_error") {
						t.Fatalf("wrong error stream: %s %s", out, diag)
					}
					return
				}
				assertSearchFlagResult(t, mode, 4, "review", false, "", out, diag)
			})
		}
	}
}
