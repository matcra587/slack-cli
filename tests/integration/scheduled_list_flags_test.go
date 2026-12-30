//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryScheduledListRangeContinuation(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, mode := range []string{"human", "json", "compact"} {
		t.Run(mode, func(t *testing.T) {
			const method = "chat.scheduledMessages.list"
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				method: func(req testutil.SlackRequest) testutil.SlackResponse {
					if req.Form.Get("cursor") == "" {
						return testutil.JSONResponse(`{"ok":true,"scheduled_messages":[{"id":"Q1","channel_id":"C123","post_at":1704067200,"text":"Review"}],"response_metadata":{"next_cursor":"page+/="}}`)
					}
					return testutil.JSONResponse(`{"ok":true,"scheduled_messages":[{"id":"Q2","channel_id":"C123","post_at":1704067201,"text":"Release"}],"response_metadata":{"next_cursor":""}}`)
				},
				"conversations.info": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"channel":{"id":"C123","name":"release"}}`)
				},
			})
			for i, cursor := range []string{"", "page+/="} {
				out, diag, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), "", "message", "scheduled", "list", "-s", "2024-01-01T00:00:00Z", "-U", "1704067202", "-C", cursor, "-L", "1", "--output="+mode, "--color=never", "--no-throttle")
				if err != nil || diag != "" {
					t.Fatalf("page %d failed: %v %s %s", i, err, out, diag)
				}
				requests := server.Requests(method)
				if len(requests) != i+1 {
					t.Fatalf("unexpected call count: %d", len(requests))
				}
				form := requests[i].Form
				if form.Get("oldest") != "1704067200" || form.Get("latest") != "1704067202" || form.Get("cursor") != cursor || form.Get("limit") != "1" {
					t.Fatalf("range changed: %v", form)
				}
				id := fmt.Sprintf("Q%d", i+1)
				if mode == "human" {
					if strings.Count(out, id) != 1 || strings.Contains(out, "has_more=true") != (i == 0) || strings.Contains(out, "next_cursor=page+/=") != (i == 0) {
						t.Fatal(out)
					}
					continue
				}
				raw := []byte(out)
				if mode == "json" {
					var frame struct {
						OK   bool
						Data json.RawMessage
					}
					if json.Unmarshal(raw, &frame) != nil || !frame.OK {
						t.Fatal(out)
					}
					raw = frame.Data
				}
				var data struct {
					Messages []struct {
						ID     string
						PostAt int `json:"post_at"`
					} `json:"scheduled_messages"`
					Pagination struct {
						More bool   `json:"has_more"`
						Next string `json:"next_cursor"`
					}
				}
				if json.Unmarshal(raw, &data) != nil || len(data.Messages) != 1 || data.Messages[0].ID != id || data.Messages[0].PostAt != 1704067200+i || data.Pagination.More != (i == 0) || (data.Pagination.Next == "page+/=") != (i == 0) {
					t.Fatal(out)
				}
			}
		})
	}
}

func TestBinaryScheduledListRequestContract(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, kind := range []string{"bot", "user"} {
		for _, mode := range []string{"json", "compact", "human"} {
			for _, tc := range []struct {
				name                   string
				args                   []string
				channel, cursor, limit string
				oldest, latest         string
				code                   int
			}{
				{name: "removed optional arguments"},
				{name: "epoch", args: []string{"-s", "0"}, oldest: "0"},
				{name: "fractional RFC3339", args: []string{"-U", "2024-01-01T00:00:00.500Z"}, latest: "1704067200"},
				{name: "same wire second", args: []string{"-s", "1704067200", "-U", "2024-01-01T00:00:00.500Z"}, code: 4},
				{name: "since only", args: []string{"--since=1704067200"}, oldest: "1704067200"},
				{name: "until only", args: []string{"--until=2024-01-01T00:00:00Z"}, latest: "1704067200"},
				{name: "range and pagination", args: []string{"--since=2023-12-31T19:00:00-05:00", "--until=1704070800", "-c", "release", "-C", "NEXT +/=", "-L", "2"}, channel: "C_RELEASE", cursor: "NEXT +/=", limit: "2", oldest: "1704067200", latest: "1704070800"},
				{name: "empty since", args: []string{"--since="}, code: 4},
				{name: "blank until", args: []string{"--until=  "}, code: 4},
				{name: "missing zone", args: []string{"--since=2024-01-01T00:00:00"}, code: 4},
				{name: "duration", args: []string{"--until=1h"}, code: 4},
				{name: "invalid time", args: []string{"--since=tomorrow"}, code: 4},
				{name: "overflow", args: []string{"--until=9223372036854775808"}, code: 4},
				{name: "equal", args: []string{"--since=1704067200", "--until=2024-01-01T00:00:00Z"}, code: 4},
				{name: "reversed", args: []string{"--since=1704067201", "--until=1704067200"}, code: 4},
				{name: "long aliases", args: []string{"--channel= release ", "--cursor=NEXT +/=", "--limit=1"}, channel: "C_RELEASE", cursor: "NEXT +/=", limit: "1"},
				{name: "short flags", args: []string{"-c", "release", "-C", "NEXT +/=", "-L", "2"}, channel: "C_RELEASE", cursor: "NEXT +/=", limit: "2"},
				{name: "zero omits limit", args: []string{"--limit=0"}},
				{name: "positive limit forwarded", args: []string{"--limit=1000000"}, limit: "1000000"},
				{name: "negative limit", args: []string{"--limit=-1"}, code: 4},
			} {
				t.Run(kind+"/"+mode+"/"+tc.name, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "config.toml")
					config := fmt.Sprintf("schema_version=\"1\"\ndefault_workspace=\"fixture\"\n[workspaces.fixture]\nname=\"fixture\"\nteam_id=\"T123\"\ntoken_type=%q\ntoken_ref=\"env:SLACK_TEST_TOKEN\"\ndefault_channel=\"C_OTHER\"\n[workspaces.fixture.aliases]\nrelease=\"C_RELEASE\"\n", kind)
					if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
						t.Fatal(err)
					}
					var lists, preflights atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if err := r.ParseForm(); err != nil {
							t.Error(err)
						}
						if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.PostForm.Get("token") != "xoxb-test" || r.Header.Get("Authorization") != "" {
							t.Error("scheduled list request method/authentication/encoding changed")
						}
						switch r.URL.Path {
						case "/api/auth.test":
							preflights.Add(1)
							w.Header().Set("X-OAuth-Scopes", "reactions:read")
							writeAuthTest(w, "T123")
						case "/api/chat.scheduledMessages.list":
							lists.Add(1)
							if r.PostForm.Get("channel") != tc.channel || r.PostForm.Get("cursor") != tc.cursor || r.PostForm.Get("limit") != tc.limit {
								t.Error("scheduled list parameters differ")
							}
							if (tc.channel == "" && r.PostForm.Has("channel")) || (tc.cursor == "" && r.PostForm.Has("cursor")) || (tc.limit == "" && r.PostForm.Has("limit")) {
								t.Error("removed optional argument still sent")
							}
							if r.PostForm.Get("oldest") != tc.oldest || r.PostForm.Get("latest") != tc.latest || (tc.oldest == "" && r.PostForm.Has("oldest")) || (tc.latest == "" && r.PostForm.Has("latest")) || r.PostForm.Has("team_id") {
								t.Error("unexpected time filters or team ID")
							}
							writeJSON(w, `{"ok":true,"scheduled_messages":[],"response_metadata":{"next_cursor":"NEXT2"}}`)
						default:
							t.Errorf("unexpected method: %s", r.URL.Path)
							w.WriteHeader(500)
						}
					}))
					defer server.Close()
					args := append([]string{"message", "scheduled", "list", "--output=" + mode, "--color=never", "--no-throttle"}, tc.args...)
					out, diagnostic, err := runSlackBinary(t, binary, path, server.URL, "", args...)
					if exitCode(err) != tc.code {
						t.Fatalf("scheduled list wrong exit: %v %s %s", err, out, diagnostic)
					}
					want := int32(1)
					if tc.code != 0 {
						want = 0
					}
					if lists.Load() != want || preflights.Load() != 0 {
						t.Fatalf("listing required an undocumented scope preflight or reached Slack for invalid input: lists=%d preflights=%d", lists.Load(), preflights.Load())
					}
					if mode == "human" {
						if tc.code == 0 && (diagnostic != "" || !strings.Contains(out, "NEXT2")) {
							t.Fatalf("missing continuation: %s %s", out, diagnostic)
						}
						if tc.code != 0 && (out != "" || diagnostic == "") {
							t.Fatal("wrong human error streams")
						}
					} else {
						if diagnostic != "" {
							t.Fatal("machine diagnostics escaped stdout")
						}
						raw := []byte(out)
						if mode == "json" || tc.code != 0 {
							var frame struct {
								OK   bool
								Data json.RawMessage
								Meta struct {
									Command    string
									Code       int `json:"exit_code"`
									Pagination struct {
										Next string `json:"next_cursor"`
									}
								}
							}
							if json.Unmarshal(raw, &frame) != nil || frame.OK != (tc.code == 0) || frame.Meta.Command != "message.scheduled.list" || frame.Meta.Code != tc.code {
								t.Fatal("invalid scheduled-list envelope")
							}
							if tc.code != 0 && (string(frame.Data) != "null" || !strings.Contains(out, "validation_error")) {
								t.Fatalf("wrong validation result: %s", out)
							}
							if tc.code == 0 && frame.Meta.Pagination.Next != "NEXT2" {
								t.Fatal("compatibility pagination missing")
							}
							raw = frame.Data
						}
						if tc.code == 0 {
							var data struct {
								Messages   []json.RawMessage `json:"scheduled_messages"`
								Pagination struct {
									Next    string `json:"next_cursor"`
									HasMore bool   `json:"has_more"`
								}
							}
							if json.Unmarshal(raw, &data) != nil || data.Messages == nil || len(data.Messages) != 0 || data.Pagination.Next != "NEXT2" || !data.Pagination.HasMore {
								t.Fatalf("empty intermediate page lost continuation: %s", raw)
							}
						}
					}
					if strings.Contains(out+diagnostic, "xoxb-test") {
						t.Fatal("token leaked")
					}
					after, err := os.ReadFile(path)
					if err != nil || string(after) != config {
						t.Fatal("listing changed prior configuration")
					}
				})
			}
		}
	}
}
