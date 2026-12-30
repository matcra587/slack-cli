//go:build integration

package integration_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryDisplayBlocks(t *testing.T) {
	const input = `[
 {"type":"card","title":{"type":"plain_text","text":"Release checks"},"body":{"type":"mrkdwn","text":"*Ready*"}},
 {"type":"data_table","caption":"Checks","page_size":1,"row_header_column_index":1,"rows":[
 [{"type":"raw_text","text":"Passed"},{"type":"raw_text","text":"Suite"}],
 [{"type":"raw_number","value":12,"text":"12 passed"},{"type":"raw_text","text":"Unit"}]]},
 {"type":"data_visualization","title":"Passed checks","chart":{"type":"bar","axis_config":{"categories":["Unit"]},"series":[{"name":"Passed","data":[{"label":"Unit","value":12}]}]}}
 ]`
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"chat.postMessage": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456"}`)
		},
		"chat.getPermalink": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"permalink":"https://fixture.invalid/message"}`)
		},
	})
	out, diag, err := runSlackBinary(t, buildSlackBinary(t), writeStatusUserConfig(t), server.BaseURL(), "", "message", "send", "--channel=C123", "--blocks", "--message", input, "--no-attribution", "--output=json")
	if err != nil || diag != "" || !json.Valid([]byte(out)) {
		t.Fatalf("send: %v stdout=%s stderr=%s", err, out, diag)
	}
	sent := server.Requests("chat.postMessage")
	if len(sent) != 1 || sent[0].Form.Get("channel") != "C123" || sent[0].Form.Has("text") {
		t.Fatal("expected one raw message to C123")
	}
	var want, got any
	if json.Unmarshal([]byte(input), &want) != nil || json.Unmarshal([]byte(sent[0].Form.Get("blocks")), &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("sent blocks: %s", sent[0].Form.Get("blocks"))
	}
}

func TestBinaryTagReadback(t *testing.T) {
	const blocks = `[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"tag","text":"Passed","color":"green"},{"type":"text","text":" 48 checks","style":{"highlight":true}}]}]}]`
	const message = `{"type":"message","ts":"1746284582.123456","user":"U1","blocks":` + blocks + `}`
	binary, config := buildSlackBinary(t), writeStatusUserConfig(t)
	for _, tc := range []struct {
		method, body string
		args         []string
	}{
		{"conversations.history", `{"ok":true,"messages":[` + message + `]}`, []string{"history", "list", "--channel=C123"}},
		{"search.messages", `{"ok":true,"messages":{"matches":[` + message + `],"pagination":{"page":1,"page_count":1}}}`, []string{"lookup", "messages", "--query=checks"}},
	} {
		for _, mode := range []string{"human", "json", "compact"} {
			t.Run(tc.method+"/"+mode, func(t *testing.T) {
				server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
					tc.method: func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(tc.body) },
				})
				out, diag, err := runSlackBinary(t, binary, config, server.BaseURL(), "", append(tc.args, "--output="+mode, "--color=never")...)
				if err != nil || diag != "" || len(server.Requests(tc.method)) != 1 {
					t.Fatalf("read: %v stdout=%s stderr=%s", err, out, diag)
				}
				if mode == "human" {
					if !strings.Contains(out, "Passed 48 checks") {
						t.Fatalf("missing label: %s", out)
					}
					return
				}
				type data struct {
					Messages []struct {
						Text   *string
						Blocks any
					}
					Matches []struct{ Text string }
				}
				var result struct {
					data
					Data data
				}
				if err := json.Unmarshal([]byte(out), &result); err != nil {
					t.Fatal(err)
				}
				if mode == "json" {
					result.data = result.Data
				}
				if tc.method == "search.messages" {
					if len(result.Matches) != 1 || result.Matches[0].Text != "Passed 48 checks" {
						t.Fatalf("missing search label: %s", out)
					}
					return
				}
				var want any
				if json.Unmarshal([]byte(blocks), &want) != nil || len(result.Messages) != 1 || result.Messages[0].Text != nil || !reflect.DeepEqual(result.Messages[0].Blocks, want) {
					t.Fatalf("changed message: %s", out)
				}
			})
		}
	}
}
