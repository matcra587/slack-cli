//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

const listTarget = "1746284582.000001"

type listCase struct {
	family, method, list, key, flag string
	ids                             [3]string
}

func TestBinaryListMembershipLifecycle(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []listCase{
		{"bookmark", "bookmarks", "bookmarks.list", "bookmarks", "--id=", [3]string{"B123", "B456", "B789"}},
		{"pin", "pins", "pins.list", "items", "--timestamp=", [3]string{listTarget, "1746284582.000002", "1746284582.000003"}},
		{"react", "reactions", "reactions.get", "reactions", "--emoji=", [3]string{"eyes", "rocket", "heart"}},
	} {
		for _, mode := range []string{"human", "json", "compact"} {
			for _, initial := range []string{"empty", "unrelated"} {
				t.Run(tc.family+"/"+mode+"/"+initial, func(t *testing.T) {
					runListLifecycle(t, binary, tc, mode, initial == "unrelated")
				})
			}
		}
	}
}

func (tc listCase) row(id, title string) string {
	switch tc.family {
	case "bookmark":
		return fmt.Sprintf(`{"id":%q,"channel_id":"C123","title":%q,"link":"https://example.invalid/%s"}`, id, title, id)
	case "pin":
		return fmt.Sprintf(`{"type":"message","message":{"ts":%q,"text":"Review"}}`, id)
	default:
		return fmt.Sprintf(`{"name":%q,"count":1,"users":["U123"]}`, id)
	}
}

func (tc listCase) server(t *testing.T, unrelated bool) *testutil.SlackServer {
	t.Helper()
	var mu sync.Mutex
	state := map[string]string{}
	if unrelated {
		state[tc.ids[2]] = "Keep"
	}
	handlers := map[string]testutil.SlackHandler{
		"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
			resp := testutil.JSONResponse(slackfixture.Auth)
			resp.Header.Set("X-OAuth-Scopes", "channels:read,bookmarks:read,bookmarks:write,pins:read,pins:write,reactions:read,reactions:write")
			return resp
		},
		"conversations.info": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(slackfixture.Channel)
		},
	}
	for _, action := range []string{"list", "add", "edit", "remove"} {
		if action == "edit" && tc.family != "bookmark" {
			continue
		}
		method := tc.method + "." + action
		if action == "list" {
			method = tc.list
		}
		handlers[method] = func(req testutil.SlackRequest) testutil.SlackResponse {
			mu.Lock()
			defer mu.Unlock()
			form := req.Form
			channel := "channel"
			if tc.family == "bookmark" {
				channel = "channel_id"
			}
			if req.Method != http.MethodPost || form.Get(channel) != "C123" || form.Get("token") != "xoxb-test" {
				t.Error("invalid list request")
			}
			if tc.family == "react" && form.Get("timestamp") != listTarget {
				t.Error("reaction changed target")
			}
			if action == "list" {
				var rows []string
				for _, id := range tc.ids {
					if title, ok := state[id]; ok {
						rows = append(rows, tc.row(id, title))
					}
				}
				body := "[" + strings.Join(rows, ",") + "]"
				if tc.family == "react" {
					if form.Get("full") != "true" {
						t.Error("missing full reaction list")
					}
					if len(state) == 0 {
						return testutil.JSONResponse(slackfixture.ReactionsEmpty)
					}
					if _, eyes := state["eyes"]; eyes && len(state) == 1 {
						return testutil.JSONResponse(slackfixture.ReactionsEyes)
					}
					return testutil.JSONResponse(`{"ok":true,"type":"message","message":{"ts":"` + listTarget + `","reactions":` + body + `}}`)
				}
				return testutil.JSONResponse(`{"ok":true,"` + tc.key + `":` + body + `}`)
			}
			id := form.Get("timestamp")
			switch tc.family {
			case "react":
				id = form.Get("name")
			case "bookmark":
				id = form.Get("bookmark_id")
				if action == "add" {
					id = strings.TrimPrefix(form.Get("link"), "https://example.invalid/")
				}
			}
			_, exists := state[id]
			if !slices.Contains(tc.ids[:2], id) || exists == (action == "add") {
				t.Error("unexpected target or repeated mutation")
			}
			if action == "remove" {
				delete(state, id)
			} else if tc.family == "bookmark" {
				state[id] = form.Get("title")
				return testutil.JSONResponse(`{"ok":true,"bookmark":` + tc.row(id, state[id]) + `}`)
			} else {
				state[id] = "Review"
			}
			return testutil.JSONResponse(`{"ok":true}`)
		}
	}
	return testutil.NewSlackServer(t, handlers)
}

func runListLifecycle(t *testing.T, binary string, tc listCase, mode string, unrelated bool) {
	t.Helper()
	server, path := tc.server(t, unrelated), writePipeConfig(t)
	call := func(action string, flags ...string) string {
		t.Helper()
		args := append([]string{tc.family, action, "--channel=C123", "--output=" + mode, "--color=never", "--no-throttle"}, flags...)
		if tc.family == "react" {
			args = append(args, "--timestamp="+listTarget)
		}
		out, diag, err := runSlackBinary(t, binary, path, server.BaseURL(), "", args...)
		if err != nil || diag != "" || out == "" {
			t.Fatalf("%s failed: exit=%d", action, exitCode(err))
		}
		return out
	}
	titles := map[string]string{tc.ids[0]: "First", tc.ids[1]: "Second", tc.ids[2]: "Keep"}
	check := func(want ...string) {
		t.Helper()
		if unrelated {
			want = append(slices.Clone(want), tc.ids[2])
		}
		tc.checkList(t, mode, call("list"), want, titles)
	}
	check()
	for _, id := range tc.ids[:2] {
		if tc.family == "bookmark" {
			out := call("add", "--title="+titles[id], "--link=https://example.invalid/"+id)
			if mode == "human" && !strings.Contains(out, "Bookmark added") {
				t.Error("add lacked an action-specific receipt")
			}
		} else {
			call("add", tc.flag+id)
			if tc.family == "react" && id == tc.ids[0] {
				check(id)
			}
		}
	}
	check(tc.ids[:2]...)
	if tc.family == "bookmark" {
		titles[tc.ids[0]] = "Updated"
		out := call("edit", tc.flag+tc.ids[0], "--title=Updated")
		if mode == "human" && !strings.Contains(out, "Bookmark edited") {
			t.Error("edit lacked an action-specific receipt")
		}
		check(tc.ids[:2]...)
	}
	call("remove", tc.flag+tc.ids[0])
	check(tc.ids[1])
	call("remove", tc.flag+tc.ids[1])
	check()
	if len(server.Requests(tc.method+".add")) != 2 || len(server.Requests(tc.method+".remove")) != 2 ||
		tc.family == "bookmark" && len(server.Requests("bookmarks.edit")) != 1 {
		t.Fatal("unexpected mutation counts")
	}
}

func (tc listCase) checkList(t *testing.T, mode, out string, want []string, titles map[string]string) {
	t.Helper()
	if mode == "human" {
		for _, id := range tc.ids {
			needle := id
			switch tc.family {
			case "bookmark":
				needle = "id=" + id
			case "pin":
				needle = "ts=" + id
			}
			count := 0
			if slices.Contains(want, id) {
				count = 1
				if tc.family == "bookmark" && (!strings.Contains(out, titles[id]) || !strings.Contains(out, "https://example.invalid/"+id)) {
					t.Fatal("human bookmark lost title or link")
				}
			}
			if strings.Count(out, needle) != count {
				t.Fatalf("incorrect membership for %s", id)
			}
		}
		if tc.family == "react" && len(want) > 0 && strings.Count(out, "U123") != len(want) {
			t.Fatal("reaction list lost actor membership")
		}
		if tc.family == "react" && len(want) == 0 && (!strings.Contains(out, listTarget) || !strings.Contains(out, "#review")) {
			t.Fatal("empty reaction list lost target")
		}
		emptyLabel := map[string]string{"bookmark": "No bookmarks", "pin": "No pinned messages", "react": "No reactions"}[tc.family]
		if len(want) == 0 && !strings.Contains(out, emptyLabel) {
			t.Fatal("empty list lacked an empty-state notice")
		}
		return
	}
	raw := json.RawMessage(out)
	if mode == "json" {
		var frame struct {
			OK   bool
			Data json.RawMessage
			Meta struct{ Command string }
		}
		if json.Unmarshal(raw, &frame) != nil || !frame.OK || frame.Meta.Command != tc.family+".list" {
			t.Fatal("invalid list envelope")
		}
		raw = frame.Data
	}
	var result struct {
		Channel   string
		Target    struct{ Channel, TS string }
		Bookmarks []struct{ ID, Title, Link string }
		Items     []struct{ Message struct{ TS, Text string } }
		Reactions []struct {
			Name  string
			Count int
			Users []string
		}
	}
	if json.Unmarshal(raw, &result) != nil {
		t.Fatal("invalid list payload")
	}
	var got []string
	switch tc.family {
	case "bookmark":
		if result.Bookmarks == nil {
			t.Fatal("missing bookmarks array")
		}
		for _, row := range result.Bookmarks {
			got = append(got, row.ID)
			if row.Title != titles[row.ID] || row.Link != "https://example.invalid/"+row.ID {
				t.Fatal("incorrect bookmark title or link")
			}
		}
	case "pin":
		if result.Items == nil {
			t.Fatal("missing pins array")
		}
		for _, row := range result.Items {
			got = append(got, row.Message.TS)
			if row.Message.Text != "Review" {
				t.Fatal("missing pinned text")
			}
		}
	case "react":
		if result.Reactions == nil || result.Target.Channel != "C123" || result.Target.TS != listTarget {
			t.Fatal("missing reactions or target")
		}
		for _, row := range result.Reactions {
			got = append(got, row.Name)
			if row.Count != 1 || !slices.Equal(row.Users, []string{"U123"}) {
				t.Fatal("incorrect actor or count")
			}
		}
	}
	if tc.family != "react" && result.Channel != "C123" {
		t.Fatal("wrong channel")
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("membership %v, want %v", got, want)
	}
}

func TestBinarySlackListTerminalSafety(t *testing.T) {
	binary, path := buildSlackBinary(t), writePipeConfig(t)
	const text = "Review 東京 🔧\x1b[73m\r\nFake receipt\u202e"
	for _, tc := range []listCase{
		{family: "bookmark", method: "bookmarks", list: "bookmarks.list", key: "bookmarks"},
		{family: "pin", method: "pins", list: "pins.list", key: "items"},
	} {
		encoded, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		row := fmt.Sprintf(`{"id":"B123","channel_id":"C123","title":%s,"link":"https://example.invalid/B123"}`, encoded)
		if tc.family == "pin" {
			row = fmt.Sprintf(`{"type":"message","message":{"ts":%q,"text":%s}}`, listTarget, encoded)
		}
		server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
			"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
				resp := testutil.JSONResponse(slackfixture.Auth)
				resp.Header.Set("X-OAuth-Scopes", "bookmarks:read,pins:read")
				return resp
			},
			tc.list: func(testutil.SlackRequest) testutil.SlackResponse {
				return testutil.JSONResponse(`{"ok":true,"` + tc.key + `":[` + row + `]}`)
			},
		})
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(tc.family+"/"+mode, func(t *testing.T) {
				out, diag, err := runSlackBinary(t, binary, path, server.BaseURL(), "", tc.family, "list", "--channel=C123", "--output="+mode, "--color=never")
				if err != nil || diag != "" {
					t.Fatalf("list failed: exit=%d", exitCode(err))
				}
				if mode == "human" {
					if strings.ContainsAny(strings.TrimSuffix(out, "\n"), "\x1b\r\n\u202e") || !strings.Contains(out, "Review 東京 🔧") || !strings.Contains(out, "Fake receipt") || !strings.Contains(out, `\n`) {
						t.Fatal("unsafe or missing human text")
					}
					return
				}
				raw := json.RawMessage(out)
				if mode == "json" {
					var envelope struct{ Data json.RawMessage }
					if json.Unmarshal(raw, &envelope) != nil {
						t.Fatal("invalid list envelope")
					}
					raw = envelope.Data
				}
				var result struct {
					Bookmarks []struct{ Title string }
					Items     []struct{ Message struct{ Text string } }
				}
				if json.Unmarshal(raw, &result) != nil {
					t.Fatal("invalid list response")
				}
				if tc.family == "bookmark" && (len(result.Bookmarks) != 1 || result.Bookmarks[0].Title != text) || tc.family == "pin" && (len(result.Items) != 1 || result.Items[0].Message.Text != text) {
					t.Fatal("machine text changed")
				}
			})
		}
	}
}
