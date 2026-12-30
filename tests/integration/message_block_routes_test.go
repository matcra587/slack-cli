//go:build integration

package integration_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryMessageBlockRoutes(t *testing.T) {
	binary := buildSlackBinary(t)
	const source = "|Code|Link|\n|---|---|\n|`abc_123`|<https://example.test>|\n\n<!channel>"
	const mutation = `{"ok":true,"channel":"C123","ts":"1746284582.123456","message":{"type":"message","ts":"1746284582.123456","text":"posted"}}`
	for _, route := range []struct {
		name, method, stdin string
		args                []string
	}{
		{"send", "chat.postMessage", "", []string{"message", "send"}},
		{"reply", "chat.postMessage", "", []string{"reply", "--parent=1746284582.000001"}},
		{"edit", "chat.update", "", []string{"message", "edit", "--timestamp=1746284582.123456"}},
		{"upload", "files.completeUploadExternal", "artifact", []string{"file", "upload", "--file=-", "--filename=review.txt"}},
	} {
		t.Run(route.name, func(t *testing.T) {
			args := append(route.args, "--channel=C123", "--no-throttle", "--output=json")
			t.Run("header limit", func(t *testing.T) {
				server := testutil.NewSlackServer(t, nil)
				raw := `[{"type":"header","text":{"type":"plain_text","text":"` + strings.Repeat("x", 151) + `"}}]`
				out, diag, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), route.stdin, append(args, "--blocks", "--message="+raw)...)
				if exitCode(err) != 4 || diag != "" || !strings.Contains(out, "validation_error") || !strings.Contains(out, `"data":null`) || len(server.Requests("auth.test")) != 0 || len(server.Requests(route.method)) != 0 || len(server.Requests("files.getUploadURLExternal")) != 0 {
					t.Fatalf("oversized header reached Slack or returned wrong result: %s %s", out, diag)
				}
			})
			t.Run("markdown and attribution", func(t *testing.T) {
				response := func(body string) testutil.SlackHandler {
					return func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(body) }
				}
				var server *testutil.SlackServer
				server = testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
					"chat.postMessage":   response(mutation),
					"chat.update":        response(mutation),
					"chat.getPermalink":  response(`{"ok":true,"permalink":"https://example.test/message"}`),
					"conversations.info": response(`{"ok":true,"channel":{"id":"C123","name":"fixture"}}`),
					"files.getUploadURLExternal": func(testutil.SlackRequest) testutil.SlackResponse {
						return testutil.JSONResponse(`{"ok":true,"file_id":"F1","upload_url":"` + server.BaseURL() + `/api/upload"}`)
					},
					"upload":                       response("{}"),
					"files.completeUploadExternal": response(`{"ok":true,"files":[{"id":"F1","name":"review.txt","size":8}]}`),
					"files.info":                   response(`{"ok":true,"file":{"id":"F1","name":"review.txt","size":8}}`),
				})
				out, diag, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), route.stdin, append(args, "--message="+source, "--attribution", "--attribution-emoji=<!here>", "--attribution-message=Check & <@U123>")...)
				requests := server.Requests(route.method)
				if err != nil || diag != "" || len(requests) != 1 || !strings.Contains(out, `"ok":true`) {
					t.Fatalf("wrong mutation result: %v %s %s", err, out, diag)
				}
				form := requests[0].Form
				type cell struct {
					Elements []struct {
						Elements []struct{ Type, Text, URL string }
					}
				}
				var blocks []struct {
					Type string
					Rows [][]cell
					Text struct {
						Text     string
						Verbatim bool
					}
					Elements []struct {
						Text     string
						Verbatim bool
					}
				}
				if json.Unmarshal([]byte(form.Get("blocks")), &blocks) != nil || len(blocks) != 3 || blocks[0].Type != "table" || len(blocks[0].Rows) != 2 || len(blocks[0].Rows[1]) != 2 {
					t.Fatalf("wrong Markdown table: %s", form.Get("blocks"))
				}
				for _, c := range blocks[0].Rows[1] {
					if len(c.Elements) != 1 || len(c.Elements[0].Elements) != 1 {
						t.Fatal("table cell missing or duplicated")
					}
				}
				code := blocks[0].Rows[1][0].Elements[0].Elements[0]
				link := blocks[0].Rows[1][1].Elements[0].Elements[0]
				if code.Type != "text" || code.Text != "abc_123" || link.Type != "link" || link.URL != "https://example.test" || link.Text != link.URL {
					t.Fatalf("wrong table content: %+v %+v", code, link)
				}
				if !blocks[1].Text.Verbatim || blocks[1].Text.Text != "&lt;!channel&gt;" {
					t.Fatal("unsafe message controls")
				}
				wantElements := 1
				if route.name == "edit" {
					wantElements++
					if len(blocks[2].Elements) != 2 || !isEditTime(blocks[2].Elements[1].Text) {
						t.Fatal("missing edit time alongside attribution")
					}
				}
				if blocks[2].Type != "context" || len(blocks[2].Elements) != wantElements || !blocks[2].Elements[0].Verbatim || blocks[2].Elements[0].Text != "&lt;!here&gt; _Check &amp; &lt;@U123&gt; (agent mode)_" {
					t.Fatalf("unsafe attribution: %s", form.Get("blocks"))
				}
				if route.name == "upload" {
					if form.Has("initial_comment") || len(server.Requests("files.getUploadURLExternal")) != 1 || len(server.Requests("upload")) != 1 {
						t.Fatal("upload missed a step or suppressed its comment blocks")
					}
				} else if form.Get("text") != strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(source) {
					t.Fatalf("unexpected fallback: %q", form.Get("text"))
				}
			})
		})
	}
}

func isEditTime(text string) bool {
	return strings.HasPrefix(text, "Edited <!date^") && strings.HasSuffix(text, " UTC>")
}

// editBody checks an unattributed edit's final context and returns the original content blocks.
func editBody(t *testing.T, raw string) string {
	t.Helper()
	var blocks []json.RawMessage
	if json.Unmarshal([]byte(raw), &blocks) != nil || len(blocks) < 2 {
		t.Errorf("missing edit context: %s", raw)
		return raw
	}
	var footer struct {
		Type     string
		Elements []struct{ Type, Text string }
	}
	if json.Unmarshal(blocks[len(blocks)-1], &footer) != nil || footer.Type != "context" || len(footer.Elements) != 1 ||
		footer.Elements[0].Type != "mrkdwn" || !isEditTime(footer.Elements[0].Text) {
		t.Errorf("wrong edit context: %s", raw)
	}
	body, err := json.Marshal(blocks[:len(blocks)-1])
	if err != nil {
		t.Error(err)
	}
	return string(body)
}
