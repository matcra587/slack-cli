package blockkit

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMarkdownTableAlignmentAndStyles(t *testing.T) {
	blocks, err := FromMarkdown("| A | B | C | D |\n| --- | :--- | :---: | ---: |\n| **bold** | _italic_ | ~~old~~ | `code` [link](https://example.org) <@U123> [bad](javascript:alert) |")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(blocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"column_settings":[{"align":"left","is_wrapped":false},{"align":"left","is_wrapped":false},{"align":"center","is_wrapped":false},{"align":"right","is_wrapped":false}]`,
		`"bold":true`,
		`"italic":true`,
		`"strike":true`,
		`"code":true`,
		`"url":"https://example.org"`,
		`\u003c@U123\u003e [bad](javascript:alert)`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s in %s", want, data)
		}
	}
}

func TestRawTableColumnSettings(t *testing.T) {
	for _, settings := range []string{
		`null`,
		`[{"is_wrapped":null}]`,
		`[{"is_wrapped":"yes"}]`,
		`[{"align":""}]`,
		`[{"align":"bad"}]`,
		`[{"align":null}]`,
		`[null]`,
		`[` + strings.Repeat("{},", 20) + `{}]`,
		`[{},{}]`,
		`[{"is_wrapped":true}]`,
	} {
		input := []byte(`[{"type":"table","rows":[[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"A"}]}]}]],"column_settings":` + settings + `}]`)
		var raw []map[string]any
		if err := json.Unmarshal(input, &raw); err != nil {
			t.Fatal(err)
		}
		rawErr := ValidateRawBlocks(raw)
		blocks, err := DecodeBlocks(input)
		if err == nil {
			err = ValidateBlocks(blocks)
		}
		if settings != `[{"is_wrapped":true}]` {
			if err == nil || rawErr == nil {
				t.Errorf("accepted %s", settings)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if rawErr != nil {
			t.Fatal(rawErr)
		}
		data, err := json.Marshal(blocks)
		if err != nil || !strings.Contains(string(data), `"align":"left","is_wrapped":true`) {
			t.Errorf("settings lost: %s %v", data, err)
		}
	}
}
