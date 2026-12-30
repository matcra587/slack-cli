//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryMessageShortcuts(t *testing.T) {
	binary, config := buildSlackBinary(t), writeStatusUserConfig(t)
	offline := shortcutOfflineURL(t)
	const ts = "1746284582.123456"
	const counts = `{"Passed":42,"Failed":3}`
	const pie = `[{"type":"data_visualization","title":"Checks","chart":{"type":"pie","segments":[{"label":"Passed","value":42},{"label":"Failed","value":3}]}}]`
	const series = `[{"type":"data_visualization","title":"Checks","chart":{"type":"%s","axis_config":{"categories":["Passed","Failed"]},
		"series":[{"name":"Value","data":[{"label":"Passed","value":42},{"label":"Failed","value":3}]}]}}]`
	const table = `[{"type":"data_table","caption":"Tests","page_size":2,"rows":[
		[{"type":"raw_text","text":"Suite"},{"type":"raw_text","text":"Count"}],
		[{"type":"raw_text","text":"Unit"},{"type":"raw_number","value":12,"text":"12"}],
		[{"type":"raw_text","text":"Smoke"},{"type":"raw_number","value":0,"text":"0"}]]}]`
	const card = `[{"type":"card","title":{"type":"plain_text","text":"Build","emoji":false},"body":{"type":"plain_text","text":"Ready","emoji":false}}]`
	path := filepath.Join(t.TempDir(), "test results.json")
	if err := os.WriteFile(path, []byte(`[{"Suite":"Unit","Count":12},{"Count":0,"Suite":"Smoke"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	postAt := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	for _, tc := range []struct {
		name, method, mode, stdin, blocks string
		args                              []string
	}{
		{"container", "chat.postMessage", "json", `{"Build":"Passed"}`, `[{"type":"container","title":{"type":"plain_text","text":"Build","emoji":false},"is_collapsible":true,"default_collapsed":true,"child_blocks":[{"type":"section","text":{"type":"plain_text","text":"Build: Passed","emoji":false}}]}]`, []string{"message", "send", "--display", "container", "--title", "Build", "--file", "-"}},
		{"layout", "chat.postMessage", "json", `[{"Build":"Passed","Tests":"42"}]`, `[{"type":"layout","label":"Build","is_label_visible":true,"grid_lines":"rows","rows":[{"items":[{"block":{"type":"section","text":{"type":"plain_text","text":"Build: Passed","emoji":false}}},{"block":{"type":"section","text":{"type":"plain_text","text":"Tests: 42","emoji":false}}}]}],"fallback":[{"type":"section","text":{"type":"plain_text","text":"Build","emoji":false}},{"type":"section","text":{"type":"plain_text","text":"Build: Passed","emoji":false}},{"type":"section","text":{"type":"plain_text","text":"Tests: 42","emoji":false}}]}]`, []string{"message", "send", "-G", "layout", "--title", "Build", "--file", "-"}},
		{"carousel", "chat.postMessage", "json", `[{"title":"Build"},{"title":"Tests"}]`, `[{"type":"carousel","elements":[{"type":"card","title":{"type":"plain_text","text":"Build","emoji":false}},{"type":"card","title":{"type":"plain_text","text":"Tests","emoji":false}}]}]`, []string{"message", "send", "--display", "carousel", "--file", "-"}},
		{"task", "chat.postMessage", "json", `{"title":"Build","status":"complete"}`, `[{"type":"task_card","task_id":"task_1","title":"Build","status":"complete"}]`, []string{"reply", "--parent", ts, "--display", "task", "--file", "-"}},
		{"plan", "chat.update", "json", `[{"title":"Build","status":"complete"}]`, `[{"type":"plan","title":"Checks","tasks":[{"title":"Build","status":"complete","task_id":"task_1"}]}]`, []string{"message", "edit", "--timestamp", ts, "--display", "plan", "--title", "Checks", "--file", "-"}},
		{"pie", "chat.postMessage", "json", counts, pie, []string{"message", "send", "--chart", "pie", "--title", "Checks", "--file", "-"}},
		{"bar", "chat.postMessage", "compact", "", fmt.Sprintf(series, "bar"), []string{"message", "send", "--chart=bar", "--title=Checks", "--message", counts}},
		{"line", "chat.postMessage", "human", "", fmt.Sprintf(series, "line"), []string{"message", "send", "-g", "line", "-T", "Checks", "--message", counts}},
		{"area reply", "chat.postMessage", "json", counts, fmt.Sprintf(series, "area"), []string{"reply", "--parent", ts, "--chart=area", "--title=Checks", "--file", "-"}},
		{"table reply", "chat.postMessage", "json", "", table, []string{"reply", "--parent", ts, "--table", "--title", "Tests", "--page-size", "2", "--file", path}},
		{"card", "chat.postMessage", "json", "", card, []string{"message", "send", "--card", "--title", "Build", "--message", `{"body":"Ready"}`}},
		{"scheduled table", "chat.scheduleMessage", "json", "", table, []string{"message", "send", "--schedule", postAt, "-d", "--title", "Tests", "-P", "2", "--file", path}},
		{"card edit", "chat.update", "compact", "", card, []string{"message", "edit", "--timestamp", ts, "-C", "--message", `{"title":"Build","body":"Ready"}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append(tc.args, "--channel=C123", "--no-attribution", "--color=never")
			out, diag, err := runSlackBinary(t, binary, config, offline, tc.stdin, append(args, "--dry-run", "--output=json")...)
			type payload struct {
				Text   string
				Blocks json.RawMessage
			}
			var preview struct {
				OK   bool
				Data struct {
					DryRun  bool `json:"dry_run"`
					Message payload
					payload
				}
			}
			if err != nil || diag != "" || json.Unmarshal([]byte(out), &preview) != nil || !preview.OK || !preview.Data.DryRun {
				t.Fatalf("preview: %v stdout=%s stderr=%s", err, out, diag)
			}
			plan := preview.Data.Message
			if tc.method == "chat.scheduleMessage" {
				plan = preview.Data.payload
			}
			var want any
			if json.Unmarshal([]byte(tc.blocks), &want) != nil || plan.Text != "" {
				t.Fatalf("unexpected preview: %s", out)
			}
			checkBlocks := func(raw string) {
				t.Helper()
				if tc.method == "chat.update" {
					raw = editBody(t, raw)
				}
				var got any
				if json.Unmarshal([]byte(raw), &got) != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("unexpected blocks: %s", raw)
				}
			}
			checkBlocks(string(plan.Blocks))
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				tc.method: func(testutil.SlackRequest) testutil.SlackResponse {
					if tc.method == "chat.scheduleMessage" {
						return testutil.JSONResponse(`{"ok":true,"channel":"C123","scheduled_message_id":"Q123"}`)
					}
					return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456","text":"Ready"}`)
				},
				"chat.getPermalink": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,"permalink":"https://fixture.invalid/message"}`)
				},
			})
			out, diag, err = runSlackBinary(t, binary, config, server.BaseURL(), tc.stdin, append(args, "--output="+tc.mode)...)
			if err != nil || diag != "" {
				t.Fatalf("send: %v stdout=%s stderr=%s", err, out, diag)
			}
			switch tc.mode {
			case "human":
				if !strings.Contains(out, "Message sent") || strings.Contains(out, counts) {
					t.Fatalf("unexpected receipt: %s", out)
				}
			case "compact":
				var result struct{ Message struct{ TS string } }
				if json.Unmarshal([]byte(out), &result) != nil || result.Message.TS != ts {
					t.Fatalf("missing compact receipt: %s", out)
				}
			default:
				var result struct{ OK bool }
				if json.Unmarshal([]byte(out), &result) != nil || !result.OK {
					t.Fatalf("missing success envelope: %s", out)
				}
			}
			sent := server.Requests(tc.method)
			if len(sent) != 1 {
				t.Fatalf("expected exactly one %s, got %d", tc.method, len(sent))
			}
			form := sent[0].Form
			if form.Get("channel") != "C123" || form.Has("text") || form.Has("attachments") ||
				tc.args[0] == "reply" && form.Get("thread_ts") != ts ||
				tc.method == "chat.update" && form.Get("ts") != ts ||
				tc.method == "chat.scheduleMessage" && form.Get("post_at") != postAt {
				t.Fatal("wrong destination, schedule or notification fields")
			}
			checkBlocks(form.Get("blocks"))
		})
	}
}

func shortcutOfflineURL(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected shortcut request to %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestBinaryMessageShortcutValidation(t *testing.T) {
	binary, config, offline := buildSlackBinary(t), writeStatusUserConfig(t), shortcutOfflineURL(t)
	path := filepath.Join(t.TempDir(), "checks.json")
	const private = "synthetic-unreviewed-value"
	if err := os.WriteFile(path, []byte("Passed: 42\nFailed: "+private+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, hint string
		args       []string
	}{
		{"YAML in JSON file", "invalid json at line 1, column 1", []string{"--chart", "pie", "--title", "Checks", "--file", path}},
		{"unknown display", "--display", []string{"--display=no-such-format", "--file", "-"}},
		{"display YAML file", "invalid json at line 1, column 1", []string{"--display", "container", "--title", "Build", "--file", path}},
		{"display and chart", "choose only one", []string{"--display", "container", "--title", "Build", "--chart=pie", "--file", "-"}},
		{"second stdin document", "json", []string{"--card", "--file", "-"}},
		{"chart missing title", "title", []string{"--chart=bar", "--message", `{"Pass":42}`}},
		{"table missing title", "title", []string{"--table", "--message", `[{"Suite":"Smoke"}]`}},
		{"blocks and chart", "chart", []string{"--blocks", "--chart=bar", "--title=Checks", "--message", `{"Passed":42}`}},
		{"table and card", "table", []string{"--table", "--card", "--title=Checks", "--message", `[{"Suite":"Smoke"}]`}},
		{"unknown chart", "chart", []string{"--chart=donut", "--title=Checks", "--message", `{"Passed":42}`}},
		{"page size without table", "page-size", []string{"--page-size=2", "--message=Review"}},
		{"explicit zero page size", "page-size", []string{"--table", "--page-size=0", "--title=Checks", "--message", `[{"Suite":"Smoke"}]`}},
		{"title without shortcut", "title", []string{"--title=Checks", "--message=Review"}},
	} {
		for _, mode := range []string{"human", "json", "compact", "preview"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				args := append([]string{"message", "send", "--channel=C123", "--color=never"}, tc.args...)
				if mode == "preview" {
					args = append(args, "--dry-run", "--output=json")
				} else {
					args = append(args, "--output="+mode)
				}
				out, diag, err := runSlackBinary(t, binary, config, offline, `{"title":"Checks"} {"body":"Ready"}`, args...)
				if exitCode(err) != 4 || strings.Contains(out+diag, private) {
					t.Fatalf("expected local validation exit 4 without echoing input, got %v", err)
				}
				reason := diag
				if mode == "human" {
					if out != "" {
						t.Fatal("human error escaped to stdout")
					}
				} else {
					var frame struct {
						OK   bool
						Meta struct {
							Exit int `json:"exit_code"`
						}
						Errors []struct{ Type, Message string }
					}
					if diag != "" || json.Unmarshal([]byte(out), &frame) != nil || frame.OK || frame.Meta.Exit != 4 || len(frame.Errors) != 1 || frame.Errors[0].Type != "validation_error" {
						t.Fatalf("invalid failure envelope: %s stderr=%s", out, diag)
					}
					reason = frame.Errors[0].Message
				}
				if strings.Contains(reason, "unknown flag") || !strings.Contains(strings.ToLower(reason), tc.hint) {
					t.Fatalf("missing %s in %q", tc.hint, reason)
				}
			})
		}
	}
}

func TestBinaryMessageHelp(t *testing.T) {
	binary, config := buildSlackBinary(t), writeStatusUserConfig(t)
	offline := shortcutOfflineURL(t)
	for _, path := range []string{"message send", "message edit", "reply"} {
		t.Run(path, func(t *testing.T) {
			args := append(strings.Fields(path), "--help")
			out, diag, err := runSlackBinary(t, binary, config, offline, "", args...)
			if err != nil || diag != "" {
				t.Fatalf("help failed: %v, stderr %q", err, diag)
			}
			for _, hint := range []string{"--dry-run", "--title", "format-msg", "Markdown"} {
				if !strings.Contains(out, hint) {
					t.Errorf("missing %q in help", hint)
				}
			}
			for _, name := range []string{"--channel", "--message", "--chart", "--attribution"} {
				var ok bool
				_, out, ok = strings.Cut(out, name)
				if !ok {
					t.Fatalf("expected recipient, message, format, then attribution in help, missing or misplaced %s", name)
				}
			}
		})
	}
}
