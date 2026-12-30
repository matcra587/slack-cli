package blockkit

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestShowLayout(t *testing.T) {
	block, err := newLayout(`[{"Z":"<@U123>","A":"*literal*"},{"B":"OK"}]`, "Build")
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
	b := decoded.BlockSet[0].(*slackgo.LayoutBlock)
	b.WithGridLines(slackgo.LayoutGridLinesRows)
	b.Rows[0].Items[0].WithWidth(slackgo.LayoutWidthWide).WithHorizontalAlignment(slackgo.LayoutHorizontalAlignmentEnd)
	if err := validateLayout(*b); err != nil {
		t.Fatal(err)
	}
	if got := layoutPlain(*b); got != "Build\nZ: <@U123> | A: *literal*\nB: OK" {
		t.Fatal(got)
	}

	section := b.Rows[0].Items[0].Block.(*SectionBlock)
	section.Text = MarkdownText("unsafe")
	if validateLayout(*b) == nil {
		t.Fatal("accepted markdown")
	}
	section.Text = PlainText("safe")
	section.Accessory = &slackgo.Accessory{}
	if validateLayout(*b) == nil {
		t.Fatal("accepted accessory")
	}
}

func TestShowLayoutInvalid(t *testing.T) {
	if _, err := newLayout(`[{"A":"ok"}]`, strings.Repeat("é", 151)); err == nil {
		t.Fatal("accepted overlong title")
	}
	for _, input := range []string{`{}`, `[]`, `[{"a":true}]`, `[{"a":" "}]`, `[{"a":"1","b":"2","c":"3","d":"4"}]`} {
		if _, err := newLayout(input, "Build"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestLayoutKeepsLabelsAndFallback(t *testing.T) {
	block, err := newLayout(`[{"Linux":"24 packages","Windows":"12 packages"},{"Integration":"1m 26s"}]`, "Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	b := block.(*slackgo.LayoutBlock)
	if b.GridLines != slackgo.LayoutGridLinesRows || b.Rows[0].Items[0].Block.(*SectionBlock).Text.Text != "Linux: 24 packages" {
		t.Fatal("expected a row divider and a readable label on one line")
	}
	if b.Fallback == nil || len(b.Fallback.BlockSet) != 4 {
		t.Fatal("missing title or cells on clients without layouts")
	}
	if got := RenderPlain(b.Fallback.BlockSet); strings.TrimSpace(got) != "Snapshot\nLinux: 24 packages\nWindows: 12 packages\nIntegration: 1m 26s" {
		t.Fatalf("fallback: %q", got)
	}
	b.WithFallback(slackgo.NewSectionBlock(MarkdownText("invalid"), nil, nil))
	if validateLayout(*b) == nil {
		t.Error("accepted a markdown fallback")
	}
}

func TestLayoutGroupsMultilineValues(t *testing.T) {
	b, err := newLayout(`[{"Packages":"Linux 24\nmacOS 12\nWindows 12","Times":"Unit 3m\r\nBuild 45s"}]`, "Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]Block{b})
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := DecodeBlocks(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBlocks(blocks); err != nil {
		t.Fatal(err)
	}
	layout := blocks[0].(*slackgo.LayoutBlock)
	if len(layout.Rows) != 1 || len(layout.Rows[0].Items) != 2 {
		t.Fatal("expected two side-by-side groups")
	}
	for _, item := range layout.Rows[0].Items {
		rich, ok := item.Block.(*RichTextBlock)
		if !ok || len(rich.Elements) != 2 {
			t.Fatal("expected a native heading and a list per group")
		}
		if rich.Elements[1].(*slackgo.RichTextList).Style != slackgo.RTEListBullet {
			t.Fatal("expected bullet points")
		}
	}
	if got := layoutPlain(*layout); got != "Snapshot\nPackages\n- Linux 24\n- macOS 12\n- Windows 12\nTimes\n- Unit 3m\n- Build 45s" {
		t.Fatalf("content or order changed: %q", got)
	}
	if got := RenderPlain(layout.Fallback.BlockSet); !strings.Contains(got, "Packages: Linux 24") || !strings.Contains(got, "Build 45s") {
		t.Fatalf("lost fallback content: %q", got)
	}
}
