package blockkit

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestShowPlan(t *testing.T) {
	block, err := newPlan(`[{"title":"Build","status":"complete","details":"*literal*"},{"title":"Deploy","status":"in_progress","output":"waiting"}]`, "Release")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(slackgo.Blocks{BlockSet: []Block{block}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), `"type":"task_card"`) != 0 || strings.Contains(string(raw), `"type":""`) || !strings.Contains(string(raw), `"task_id":"task_1"`) {
		t.Fatal(string(raw))
	}
	var decoded slackgo.Blocks
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	got := elementValue(decoded.BlockSet[0]).(slackgo.PlanBlock)
	if err := validatePlan(got); err != nil {
		t.Fatal(err)
	}
	if text := planPlain(got); text != "Release\n[complete] Build\n*literal*\n[in_progress] Deploy\nwaiting" {
		t.Fatal(text)
	}
}

func TestShowPlanInvalid(t *testing.T) {
	for _, input := range []string{`[]`, `[{"title":"Build","status":"complete","id":"task_2"},{"title":"Deploy","status":"error"}]`, `[{"status":"complete"}]`} {
		if _, err := newPlan(input, "Release"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
