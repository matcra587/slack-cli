package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/gechr/x/shell"
	"github.com/matcra587/slack-cli/internal/agenthelp"
	"github.com/matcra587/slack-cli/internal/config"
	slackgo "github.com/slack-go/slack"
)

func TestFormatGuidePlanPreviews(t *testing.T) {
	guide := strings.ReplaceAll(agenthelp.GetGuideSection("format-msg"), "\\\n", " ")
	var steps []string
	for line := range strings.Lines(guide) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "slick message ") || !strings.Contains(line, "--display plan") {
			continue
		}
		args, err := shell.Split(line)
		if err != nil || !slices.Contains(args, "--dry-run") || !slices.Contains(args, "--message") {
			t.Fatalf("expected an inline plan preview, got %q (%v)", line, err)
		}
		stdout, stderr, err := executeTestRoot(t, workspaceConfig(config.TokenTypeUser), "http://127.0.0.1:1", "", args[1:])
		if err != nil || stderr != "" {
			t.Fatalf("%s: %v, stderr=%s", line, err, stderr)
		}
		var result struct {
			OK   bool
			Data struct {
				DryRun  bool `json:"dry_run"`
				Message struct{ Blocks slackgo.Blocks }
			}
		}
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		blocks := result.Data.Message.Blocks.BlockSet
		if args[2] == "edit" {
			if len(blocks) != 2 || blocks[1].BlockType() != slackgo.MBTContext {
				t.Fatalf("expected edit time after plan: %s", stdout)
			}
			blocks = blocks[:1]
		}
		if !result.OK || !result.Data.DryRun || len(blocks) != 1 || blocks[0].BlockType() != slackgo.MBTPlan {
			t.Fatalf("expected one plan in preview: %s", stdout)
		}
		steps = append(steps, args[2])
		for _, task := range blocks[0].(*slackgo.PlanBlock).Tasks {
			steps = append(steps, task.TaskID+"="+string(task.Status))
		}
	}
	want := []string{"send", "test=complete", "notes=in_progress", "edit", "test=complete", "notes=complete"}
	if !slices.Equal(steps, want) {
		t.Fatalf("plan steps = %v, want %v", steps, want)
	}
}
