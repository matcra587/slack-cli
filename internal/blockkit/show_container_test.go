package blockkit

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestShowContainer(t *testing.T) {
	block, err := newContainer(`{"Z":"<@U123>","A":"*literal*"}`, "Build")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(slackgo.Blocks{BlockSet: []Block{block}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded slackgo.Blocks
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	b := decoded.BlockSet[0].(*slackgo.ContainerBlock)
	b.WithWidth(slackgo.ContainerWidthWide)
	if err := validateContainer(*b); err != nil {
		t.Fatal(err)
	}
	if got := containerPlain(*b); got != "Build\nZ: <@U123>\nA: *literal*" {
		t.Fatal(got)
	}
	if !b.DefaultCollapsed || !b.IsCollapsible {
		t.Fatal("expected collapsed container")
	}
	section := b.ChildBlocks.BlockSet[0].(*SectionBlock)
	b.Title = MarkdownText("unsafe")
	if validateContainer(*b) == nil {
		t.Fatal("accepted markdown title")
	}
	b.Title = PlainText("Build")
	section.Text = MarkdownText("unsafe")
	if validateContainer(*b) == nil {
		t.Fatal("accepted markdown")
	}
	section.Text = PlainText("safe")
	section.Accessory = &slackgo.Accessory{}
	if validateContainer(*b) == nil {
		t.Fatal("accepted accessory")
	}
}

func TestShowContainerInvalid(t *testing.T) {
	if _, err := newContainer(`{"A":"ok"}`, strings.Repeat("é", 151)); err == nil {
		t.Fatal("accepted overlong title")
	}
	for _, input := range []string{`[]`, `{}`, `{"a":1}`, `{"a":" "}`} {
		if _, err := newContainer(input, "Build"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
