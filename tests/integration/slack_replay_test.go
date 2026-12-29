//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

func TestBinarySlackReplay(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct {
		name, method, response string
		args                   []string
	}{
		{"history", "conversations.history", slackfixture.History, []string{"history", "list", "--channel=C123"}},
		{"empty_history", "conversations.history", slackfixture.HistoryEmpty, []string{"history", "list", "--channel=C123"}},
		{"missing_thread", "conversations.replies", slackfixture.ThreadMissing, []string{"history", "list", "--channel=C123", "--thread=" + listTarget}},
		{"channel", "conversations.info", slackfixture.Channel, []string{"lookup", "channel", "--channel=C123"}},
		{"user", "users.info", slackfixture.User, []string{"lookup", "user", "--user=U123"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handlers := map[string]testutil.SlackHandler{
				"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
					resp := testutil.JSONResponse(slackfixture.Auth)
					resp.Header.Set("X-OAuth-Scopes", "channels:history,channels:read,users:read")
					return resp
				},
				"conversations.info": func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(slackfixture.Channel)
				},
			}
			handlers[tc.method] = func(testutil.SlackRequest) testutil.SlackResponse {
				return testutil.JSONResponse(tc.response)
			}
			server := testutil.NewSlackServer(t, handlers)
			args := append(tc.args, "--output=json", "--no-throttle")
			out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", args...)
			requests := server.Requests(tc.method)
			if len(requests) != 1 || requests[0].Method != http.MethodPost || requests[0].Form.Get("token") != "xoxb-test" {
				t.Fatal("expected one authenticated SDK request")
			}
			form := requests[0].Form
			if tc.method == "users.info" && form.Get("user") != "U123" ||
				tc.method != "users.info" && form.Get("channel") != "C123" ||
				tc.method == "conversations.replies" && form.Get("ts") != listTarget {
				t.Fatal("incorrect request target")
			}
			var result struct {
				OK   bool
				Meta struct {
					Command string
					Exit    int `json:"exit_code"`
				}
				Errors []struct{ Type, Message string }
				Data   *struct {
					User, Channel struct{ ID, Name string }
					Messages      []struct{ User, TS, Text string }
				}
			}
			if diag != "" || strings.Contains(out, "xoxb-test") || json.Unmarshal([]byte(out), &result) != nil ||
				result.Meta.Command != strings.Join(tc.args[:2], ".") || result.Meta.Exit != exitCode(err) {
				t.Fatal("invalid JSON envelope or output streams")
			}
			if tc.response == slackfixture.ThreadMissing {
				if exitCode(err) != 2 || result.OK || result.Data != nil || len(result.Errors) != 1 ||
					result.Errors[0].Type != "not_found" || result.Errors[0].Message != "thread_not_found" {
					t.Fatal("missing thread lost its classification")
				}
				return
			}
			data := result.Data
			if err != nil || !result.OK || data == nil || len(result.Errors) != 0 {
				t.Fatalf("unexpected failure: exit=%d", exitCode(err))
			}
			switch tc.response {
			case slackfixture.History:
				if len(data.Messages) != 1 || data.Messages[0].User != "U123" || data.Messages[0].TS != listTarget || data.Messages[0].Text != "Release review" {
					t.Fatal("history changed the message")
				}
			case slackfixture.HistoryEmpty:
				if data.Messages == nil || len(data.Messages) != 0 {
					t.Fatal("expected an empty message array")
				}
			case slackfixture.Channel:
				if data.Channel.ID != "C123" || data.Channel.Name != "review" {
					t.Fatal("incorrect channel")
				}
			case slackfixture.User:
				if data.User.ID != "U123" || data.User.Name != "reviewer" {
					t.Fatal("incorrect user")
				}
			}
		})
	}
}
