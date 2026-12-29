//go:build integration

package integration_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

func TestBinaryDMRequiresConfirmedChannelBeforeSending(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, op := range []struct {
		method, recipients, ids, channel, scope string
	}{
		{"chat.postMessage", "U1", "U1", "D1", "im:write"},
		{"chat.scheduleMessage", "U1,reviewer@example.test", "U1,U2", "G1", "mpim:write"},
	} {
		for _, tc := range []struct {
			name, body string
			exit       int
		}{
			{"missing acknowledgement", `{"channel":{"id":"D1"}}`, 5},
			{"false with ID", `{"ok":false,"channel":{"id":"D1"}}`, 5},
			{"conflicting acknowledgement", `{"ok":true,"error":"invalid_auth","channel":{"id":"D1"}}`, 5},
			{"missing channel", `{"ok":true}`, 5},
			{"null channel", `{"ok":true,"channel":null}`, 5},
			{"missing ID", `{"ok":true,"channel":{}}`, 5},
			{"blank ID", `{"ok":true,"channel":{"id":" "}}`, 5},
			{"padded ID", `{"ok":true,"channel":{"id":" D1 "}}`, 5},
			{"multiple IDs", `{"ok":true,"channel":{"id":"D1,D2"}}`, 5},
			{"permission", slackfixture.MissingScope(t, "conversations.open", op.scope), 1},
			{"synthetic error with stale channel", `{"ok":false,"error":"invalid_auth","channel":{"id":"` + op.channel + `"}}`, 1},
			{"already open", `{"ok":true,"already_open":true,"channel":{"id":"` + op.channel + `"}}`, 0},
		} {
			for _, mode := range []string{"human", "json", "compact"} {
				t.Run(op.method+"/"+tc.name+"/"+mode, func(t *testing.T) {
					server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
						"users.lookupByEmail": func(r testutil.SlackRequest) testutil.SlackResponse {
							if r.Form.Get("email") != "reviewer@example.test" {
								t.Error("wrong lookup email")
							}
							return testutil.JSONResponse(`{"ok":true,"user":{"id":"U2"}}`)
						},
						"conversations.open": func(r testutil.SlackRequest) testutil.SlackResponse {
							if r.Method != http.MethodPost || r.Form.Get("users") != op.ids || r.Form.Get("return_im") != "true" {
								t.Error("wrong conversation request")
							}
							return testutil.JSONResponse(tc.body)
						},
						"chat.postMessage": func(testutil.SlackRequest) testutil.SlackResponse {
							return testutil.JSONResponse(`{"ok":true,"channel":"D1","ts":"1746284582.123456"}`)
						},
						"chat.scheduleMessage": func(testutil.SlackRequest) testutil.SlackResponse {
							return testutil.JSONResponse(`{"ok":true,"channel":"G1","scheduled_message_id":"Q1"}`)
						},
						"chat.getPermalink": func(testutil.SlackRequest) testutil.SlackResponse {
							return testutil.JSONResponse(`{"ok":false,"permalink":"https://fixture.invalid/unconfirmed"}`)
						},
					})
					args := []string{"message", "send", "--user=" + op.recipients, "--message=PR review", "--no-attribution", "--no-throttle", "--color=never", "--output=" + mode}
					if op.method == "chat.scheduleMessage" {
						args = append(args, "--schedule=90m")
					}
					out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", args...)
					writes := len(server.Requests("chat.postMessage")) + len(server.Requests("chat.scheduleMessage"))
					if exitCode(err) != tc.exit || len(server.Requests("conversations.open")) != 1 {
						t.Fatalf("exit=%d want=%d opens=%d writes=%d", exitCode(err), tc.exit, len(server.Requests("conversations.open")), writes)
					}
					if len(server.Requests("users.lookupByEmail")) != strings.Count(op.recipients, "@") {
						t.Fatal("unexpected number of email lookups")
					}
					if tc.exit != 0 {
						if writes != 0 {
							t.Fatalf("attempted %d writes after invalid conversation", writes)
						}
						assertSlackFailure(t, out, diag, mode, "message.send", tc.exit)
						return
					}
					sent := server.Requests(op.method)
					if writes != 1 || len(sent) != 1 || sent[0].Form.Get("channel") != op.channel || out == "" || diag != "" || strings.Contains(out, "unconfirmed") {
						t.Fatal("expected one confirmed write and no unconfirmed permalink")
					}
				})
			}
		}
	}
}
