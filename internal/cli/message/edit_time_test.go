package message_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/matcra587/slack-cli/internal/blockkit"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/matcra587/slack-cli/internal/config"
)

func TestMessageEditTimeInPreviewAndUpdate(t *testing.T) {
	const want = "Edited <!date^1777813680^{date_short} at {time}|2026-05-03 13:08 UTC>"
	for _, tc := range []struct {
		name, kind, fallback string
		flags                []string
	}{
		{"Markdown", "section", "Ready", []string{"--message=Ready", "--no-attribution"}},
		{"raw", "divider", "", []string{"--blocks", `--message=[{"type":"divider"}]`, "--no-attribution"}},
		{"chart", "data_visualization", "", []string{"--chart=pie", "--title=Checks", `--message={"Passed":42}`, "--no-attribution"}},
		{"plan with attribution", "plan", "", []string{"--display=plan", "--title=Checks", `--message=[{"title":"Build","status":"complete"}]`, "--attribution"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := ownedMessageMutationServer(t, "chat.update")
			args := append([]string{"message", "edit", "--channel=C123", "--timestamp=1746284582.123456"}, tc.flags...)
			run := func(args []string) string {
				t.Helper()
				out, diag, err := executeTestRoot(t, workspaceConfig(config.TokenTypeBot), server.BaseURL(), "", args)
				if err != nil || diag != "" {
					t.Fatalf("edit failed: %v %s %s", err, out, diag)
				}
				return out
			}
			var preview struct {
				Data struct {
					Message struct {
						Text   string
						Blocks json.RawMessage
					}
					DryRun bool `json:"dry_run"`
				}
			}
			if err := json.Unmarshal([]byte(run(append(args, "--dry-run"))), &preview); err != nil {
				t.Fatal(err)
			}
			if !preview.Data.DryRun || len(server.Requests("chat.update")) != 0 || preview.Data.Message.Text != tc.fallback {
				t.Fatalf("unexpected preview: %+v", preview.Data)
			}
			run(args)
			updates := server.Requests("chat.update")
			if len(updates) != 1 || updates[0].Form.Get("text") != tc.fallback {
				t.Fatal("expected one edit with unchanged notification text")
			}
			for _, raw := range []string{string(preview.Data.Message.Blocks), updates[0].Form.Get("blocks")} {
				var blocks []struct {
					Type     string
					Elements []struct{ Type, Text string }
				}
				if json.Unmarshal([]byte(raw), &blocks) != nil || len(blocks) != 2 || blocks[0].Type != tc.kind || blocks[1].Type != "context" {
					t.Errorf("want %s and visible edit time, got %s", tc.kind, raw)
					continue
				}
				elements := blocks[1].Elements
				if len(elements) == 0 || elements[len(elements)-1].Type != "mrkdwn" || elements[len(elements)-1].Text != want || strings.Count(raw, "!date^") != 1 {
					t.Errorf("expected one edit time from request clock, got %s", raw)
				}
			}
		})
	}
}

func TestMessageEditTimeReplacesOnlyOwnContextAtLimit(t *testing.T) {
	const ownContext = `{"type":"context","block_id":"slick_edit_123","elements":[{"type":"mrkdwn","text":"Edited by the release owner"}]}`
	body, err := blockkit.DecodeBlocks([]byte("[" + strings.Repeat(`{"type":"divider"},`, 48) + ownContext + "]"))
	if err != nil {
		t.Fatal(err)
	}
	previous := time.Date(2026, 4, 10, 12, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	saved, err := blockkit.WithEditTime(body, previous, blockkit.AttributionBlock(":rocket:", "release"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(saved)
	if err != nil || !strings.Contains(string(raw), "2026-04-10 16:00 UTC") {
		t.Fatalf("expected UTC fallback for previous edit: %s (%v)", raw, err)
	}
	server := ownedMessageMutationServer(t, "chat.update")
	args := []string{"message", "edit", "--channel=C123", "--timestamp=1746284582.123456", "--blocks", "--file=-", "--attribution", "--attribution-emoji=:white_check_mark:"}
	out, diag, err := executeTestRoot(t, workspaceConfig(config.TokenTypeUser), server.BaseURL(), string(raw), args)
	updates := server.Requests("chat.update")
	if err != nil || diag != "" || len(updates) != 1 {
		t.Fatalf("saved edit failed: %v %s %s", err, out, diag)
	}
	got := updates[0].Form.Get("blocks")
	var blocks []json.RawMessage
	if json.Unmarshal([]byte(got), &blocks) != nil || len(blocks) != 50 || !strings.Contains(string(blocks[48]), "Edited by the release owner") ||
		strings.Count(got, "!date^") != 1 || !strings.Contains(string(blocks[49]), "2026-05-03 13:08 UTC") ||
		!strings.Contains(got, ":white_check_mark:") || strings.Contains(got, ":rocket:") {
		t.Fatalf("edit failed to preserve body and replace footer: %s", got)
	}
}

func TestMessageEditTimeRequiresSpaceBeforeSlack(t *testing.T) {
	server := ownedMessageMutationServer(t, "chat.update")
	body := "[" + strings.Repeat(`{"type":"divider"},`, 49) + `{"type":"divider"}]`
	args := []string{"message", "edit", "--channel=C123", "--timestamp=1746284582.123456", "--blocks", "--message=" + body, "--no-attribution"}
	out, diag, err := executeTestRoot(t, workspaceConfig(config.TokenTypeUser), server.BaseURL(), "", args)
	commandErr, ok := errors.AsType[clioutput.CommandError](err)
	if !ok || commandErr.CLIError.ExitCode != 4 || diag != "" || !strings.Contains(out, "edit time") || len(server.Requests("auth.test")) != 0 || len(server.Requests("chat.update")) != 0 {
		t.Fatalf("expected local validation failure: %v %s %s", err, out, diag)
	}
}

func TestMessageEditTimePreservesClearWithAttribution(t *testing.T) {
	server := ownedMessageMutationServer(t, "chat.update")
	args := []string{"message", "edit", "--channel=C123", "--timestamp=1746284582.123456", "--blocks", "--message=[]", "--attribution"}
	out, diag, err := executeTestRoot(t, workspaceConfig(config.TokenTypeUser), server.BaseURL(), "", args)
	updates := server.Requests("chat.update")
	if err != nil || diag != "" || len(updates) != 1 || updates[0].Form.Get("blocks") != "[]" || updates[0].Form.Has("text") || !strings.Contains(out, `"attribution":false`) {
		t.Fatalf("expected clear without footer or replacement text: %v %s %s", err, out, diag)
	}
}
