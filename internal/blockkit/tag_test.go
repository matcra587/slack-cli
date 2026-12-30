package blockkit

import (
	"testing"

	slackgo "github.com/slack-go/slack"
)

func TestRichTextTag(t *testing.T) {
	tag := slackgo.NewRichTextSectionTagElement("Ready", nil)
	tag.Color = slackgo.RichTextTagColorGreen
	block := slackgo.NewRichTextBlock("", slackgo.NewRichTextSection(tag))
	blocks := []Block{block}
	for _, got := range []string{RenderPlain(blocks), RenderMarkdown(blocks), RichTextPlain(block)} {
		if got != "Ready" && got != "Ready\n" {
			t.Errorf("rendered %q, want Ready", got)
		}
	}
	rawTag := map[string]any{"type": "tag", "text": "Ready", "color": "green"}
	raw := []map[string]any{{"type": "rich_text", "elements": []any{map[string]any{"type": "rich_text_section", "elements": []any{rawTag}}}}}
	if err := ValidateRawBlocks(raw); err != nil {
		t.Error(err)
	}
	if err := ValidateBlocks(blocks); err != nil {
		t.Error(err)
	}
	tag.Color = "pink"
	rawTag["color"] = "pink"
	if ValidateBlocks(blocks) == nil || ValidateRawBlocks(raw) == nil {
		t.Error("accepted pink")
	}
	tag.Color = ""
	delete(rawTag, "color")
	if err := ValidateBlocks(blocks); err != nil {
		t.Error(err)
	}
	if err := ValidateRawBlocks(raw); err != nil {
		t.Error(err)
	}
	tag.Text = ""
	rawTag["text"] = ""
	if ValidateBlocks(blocks) == nil || ValidateRawBlocks(raw) == nil {
		t.Error("accepted empty text")
	}
}
