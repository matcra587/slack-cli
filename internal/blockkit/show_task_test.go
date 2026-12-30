package blockkit

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestShowTask(t *testing.T) {
	block, err := newTask(`{"status":"error","details":"*literal*","output":"failed"}`, "Build")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(slackgo.Blocks{BlockSet: []Block{block}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), `"type":"task_card"`) != 1 || strings.Contains(string(raw), `"type":""`) || !strings.Contains(string(raw), `"task_id":"task_1"`) {
		t.Fatal(string(raw))
	}
	var decoded slackgo.Blocks
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	got := elementValue(decoded.BlockSet[0]).(slackgo.TaskCardBlock)
	if err := validateTask(got); err != nil {
		t.Fatal(err)
	}
	if text := taskPlain(got); text != "[error] Build\n*literal*\nfailed" {
		t.Fatal(text)
	}
}

func TestShowTaskInvalid(t *testing.T) {
	for _, input := range []string{`{"status":"pending"}`, `{"title":"Build","status":"complete"}`, `{"status":"complete","details":true}`, `{"status":"error","id":""}`, `{"status":"complete","extra":"x"}`} {
		if _, err := newTask(input, "Release"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
