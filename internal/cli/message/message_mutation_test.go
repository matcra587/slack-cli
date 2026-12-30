package message_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/config"
	"github.com/matcra587/slack-cli/internal/testutil"
	slackgo "github.com/slack-go/slack"
)

func TestMessageEditCommandUpdatesOwnedMessage(t *testing.T) {
	server := ownedMessageMutationServer(t, "chat.update")

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--message", "new"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, `"message"`) {
		t.Fatalf("stdout = %s, want edited message", stdout)
	}
}

func TestMessageEditCommandSupportsBlockInput(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"user_id":"U123","team_id":"T123"}`)
		},
		"conversations.history": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"messages":[{"type":"message","user":"U123","text":"old","ts":"1746284582.123456"}]}`)
		},
		"chat.update": func(req testutil.SlackRequest) testutil.SlackResponse {
			var blocks []map[string]any
			if err := json.Unmarshal([]byte(req.Form.Get("blocks")), &blocks); err != nil {
				t.Fatalf("blocks form value is not JSON: %v", err)
			}
			text := blocks[0]["text"].(map[string]any)
			if text["text"] != "edit block" {
				t.Fatalf("block text = %q, want edit block", text["text"])
			}
			return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456","message":{"type":"message","user":"U123","text":"edit block","ts":"1746284582.123456"}}`)
		},
	})

	_, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--blocks", "--message", `[{"type":"section","text":{"type":"mrkdwn","text":"edit block"}}]`},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
}

func TestMessageEditCommandRejectsMalformedBlockInput(t *testing.T) {
	server := testutil.NewSlackServer(t, nil)

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--blocks", "--message", `not-json`},
	)
	if stderr != "" {
		t.Fatalf("unexpected machine diagnostics: %s", stderr)
	}
	if err == nil {
		t.Fatal("Execute returned nil error, want malformed block validation error")
	}
	if got := len(server.Requests("chat.update")); got != 0 {
		t.Fatalf("chat.update requests = %d, want 0", got)
	}
	if !strings.Contains(stdout, `"type":"validation_error"`) {
		t.Fatalf("stdout = %s, want validation_error", stdout)
	}
}

func TestMessageEditCommandConvertsMarkdownList(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"auth.test": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"user_id":"U123","team_id":"T123"}`)
		},
		"conversations.history": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"messages":[{"type":"message","user":"U123","text":"old","ts":"1746284582.123456"}]}`)
		},
		"chat.update": func(req testutil.SlackRequest) testutil.SlackResponse {
			var blocks slackgo.Blocks
			if err := json.Unmarshal([]byte(req.Form.Get("blocks")), &blocks); err != nil {
				t.Fatal(err)
			}
			if len(blocks.BlockSet) != 2 || blocks.BlockSet[1].BlockType() != slackgo.MBTContext {
				t.Fatalf("blocks = %#v", blocks)
			}
			body, ok := blocks.BlockSet[0].(*slackgo.RichTextBlock)
			if !ok || len(body.Elements) != 1 {
				t.Fatalf("body = %#v", body)
			}
			list, ok := body.Elements[0].(*slackgo.RichTextList)
			if !ok || list.Style != slackgo.RTEListBullet || len(list.Elements) != 2 {
				t.Fatalf("list = %#v", body.Elements)
			}
			for i, want := range []string{"fixed", "verified"} {
				section, ok := list.Elements[i].(*slackgo.RichTextSection)
				if !ok || len(section.Elements) != 1 {
					t.Fatalf("item = %#v", list.Elements[i])
				}
				text, ok := section.Elements[0].(*slackgo.RichTextSectionTextElement)
				if !ok || text.Text != want {
					t.Fatalf("expected %q, got %#v", want, section.Elements)
				}

			}
			return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456","message":{"type":"message","user":"U123","text":"fixed","ts":"1746284582.123456"}}`)
		},
	})

	_, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--message", "- fixed\n- verified\n"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
}

func TestMessageEditCommandRejectsInvalidRawBlockRequiredFieldsBeforeSlackRequest(t *testing.T) {
	server := testutil.NewSlackServer(t, nil)

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--blocks", "--message", `[{"type":"image","alt_text":"missing-url"}]`},
	)
	if err == nil {
		t.Fatal("Execute returned nil error, want raw block validation error")
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	for _, method := range []string{"auth.test", "conversations.replies", "chat.update"} {
		if got := len(server.Requests(method)); got != 0 {
			t.Fatalf("%s requests = %d, want 0", method, got)
		}
	}
	if !strings.Contains(stdout, `"type":"validation_error"`) || !strings.Contains(stdout, "image_url or slack_file is required") {
		t.Fatalf("stdout = %s, want image validation error", stdout)
	}
}

func TestMessageEditCommandDryRunSkipsOwnershipAndMutation(t *testing.T) {
	server := testutil.NewSlackServer(t, nil)

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--message", "preview", "--dry-run"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
	for _, method := range []string{"auth.test", "conversations.replies", "chat.update"} {
		if got := len(server.Requests(method)); got != 0 {
			t.Fatalf("%s requests = %d, want 0", method, got)
		}
	}
	if !strings.Contains(stdout, `"dry_run":true`) {
		t.Fatalf("stdout = %s, want dry_run true", stdout)
	}
}

func TestMessageEditCommandMapsCantUpdateMessageToValidationError(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"chat.update": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":false,"error":"cant_update_message"}`)
		},
	})

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "edit", "--channel", "C123", "--timestamp", "1746284582.123456", "--message", "new"},
	)
	if err == nil {
		t.Fatal("Execute returned nil error, want validation_error for cant_update_message")
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, `"type":"validation_error"`) || !strings.Contains(stdout, "cant_update_message") {
		t.Fatalf("stdout = %s, want validation_error containing cant_update_message", stdout)
	}
}

func TestMessageDeleteCommandRequiresForce(t *testing.T) {
	server := testutil.NewSlackServer(t, nil)

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "delete", "--channel", "C123", "--timestamp", "1746284582.123456"},
	)
	if err == nil {
		t.Fatal("Execute returned nil error, want force validation error")
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, `"type":"validation_error"`) {
		t.Fatalf("stdout = %s, want validation_error", stdout)
	}
}

func TestMessageDeleteCommandDryRunSkipsOwnershipAndMutation(t *testing.T) {
	server := testutil.NewSlackServer(t, nil)

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "delete", "--channel", "C123", "--timestamp", "1746284582.123456", "--dry-run"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
	for _, method := range []string{"auth.test", "conversations.replies", "chat.delete"} {
		if got := len(server.Requests(method)); got != 0 {
			t.Fatalf("%s requests = %d, want 0", method, got)
		}
	}
	if !strings.Contains(stdout, `"dry_run":true`) {
		t.Fatalf("stdout = %s, want dry_run true", stdout)
	}
}

func TestMessageDeleteCommandDeletesOwnedMessageWithForce(t *testing.T) {
	server := ownedMessageMutationServer(t, "chat.delete")

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "delete", "--channel", "C123", "--timestamp", "1746284582.123456", "--force"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, `"command":"message.delete"`) {
		t.Fatalf("stdout = %s, want message.delete result", stdout)
	}
}

func TestMessageDeleteCommandDeletesThreadReplyWithForce(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"chat.delete": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.999999"}`)
		},
	})

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "delete", "--channel", "C123", "--timestamp", "1746284582.999999", "--force"},
	)
	if err != nil {
		t.Fatalf("Execute returned error: %v\nstderr=%s", err, stderr)
	}
	if !strings.Contains(stdout, `"command":"message.delete"`) {
		t.Fatalf("stdout = %s, want message.delete result", stdout)
	}
}

func TestMessageDeleteCommandMapsCantDeleteMessageToValidationError(t *testing.T) {
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"chat.delete": func(testutil.SlackRequest) testutil.SlackResponse {
			return testutil.JSONResponse(`{"ok":false,"error":"cant_delete_message"}`)
		},
	})

	stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(),
		"",
		[]string{"message", "delete", "--channel", "C123", "--timestamp", "1746284582.123456", "--force"},
	)
	if err == nil {
		t.Fatal("Execute returned nil error, want validation_error for cant_delete_message")
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, `"type":"validation_error"`) || !strings.Contains(stdout, "cant_delete_message") {
		t.Fatalf("stdout = %s, want validation_error containing cant_delete_message", stdout)
	}
}

func ownedMessageMutationServer(t *testing.T, mutation string) *testutil.SlackServer {
	t.Helper()
	handlers := map[string]testutil.SlackHandler{
		mutation: func(testutil.SlackRequest) testutil.SlackResponse {
			if mutation == "chat.delete" {
				return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456"}`)
			}
			return testutil.JSONResponse(`{"ok":true,"channel":"C123","ts":"1746284582.123456","message":{"type":"message","user":"U123","text":"new","ts":"1746284582.123456"}}`)
		},
	}
	return testutil.NewSlackServer(t, handlers)
}
