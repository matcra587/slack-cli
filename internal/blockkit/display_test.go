package blockkit

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestDisplayBlocks(t *testing.T) {
	const card = `{"type":"card","title":{"type":"plain_text","text":"Ready"}}`
	const table = `{"type":"data_table","caption":"Results","rows":[[{"type":"raw_text","text":"Count"}],[{"type":"raw_number","text":"Zero","value":0}]]}`
	const pie = `{"type":"data_visualization","title":"Checks","chart":{"type":"pie","segments":[{"label":"Passed","value":1}]}}`
	const series = `{"type":"data_visualization","title":"Checks","chart":{"type":"line","axis_config":{"categories":["Unit"]},"series":[{"name":"Passed","data":[{"label":"Unit","value":-1}]}]}}`
	for _, tc := range []struct{ name, input, want string }{
		{"card", card, ""},
		{"card text limit", strings.Replace(card, "Ready", strings.Repeat("✓", 151), 1), "150"},
		{"rich cell", strings.Replace(table, `{"type":"raw_number","text":"Zero","value":0}`, `{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Ready"}]}]}`, 1), ""},
		{"table text total", strings.Replace(table, "Zero", strings.Repeat("A", 10000), 1) + "," + table, ""},
		{"table text overflow", strings.Replace(table, "Zero", strings.Repeat("A", 10000), 1) + "," + strings.Replace(table, "Zero", strings.Repeat("B", 10000), 1), "20000"},
		{"12 pie segments", strings.Replace(pie, `{"label":"Passed","value":1}`, strings.Repeat(`{"label":"Passed","value":1},`, 11)+`{"label":"Queued","value":2}`, 1), ""},
		{"bad category", strings.Replace(series, `"label":"Unit"`, `"label":"Other"`, 1), "category"},
		{"table", table, ""},
		{"pie", pie, ""},
		{"line", series, ""},
		{"area", strings.Replace(series, "line", "area", 1), ""},
		{"bar", strings.Replace(series, "line", "bar", 1), ""},
		{"card actions", `{"type":"card","actions":[{"type":"button","text":{"type":"plain_text","text":"Go"},"action_id":"go"}]}`, "actions"},
		{"empty card", `{"type":"card"}`, "title"},
		{"icon conflict", `{"type":"card","body":{"type":"mrkdwn","text":"Ready"},"icon":{},"slack_icon":{}}`, "icon"},
		{"page zero", strings.Replace(table, `{"type":"data_table"`, `{"type":"data_table","page_size":0`, 1), "page_size"},
		{"missing number", strings.Replace(table, `,"value":0`, "", 1), "value"},
		{"lossy number", strings.Replace(table, `"value":0`, `"value":9007199254740993`, 1), "precision"},
		{"action cell", strings.Replace(table, "raw_number", "action_cell", 1), "action_cell"},
		{"uneven rows", strings.Replace(table, `"value":0}`, `"value":0},{"type":"raw_text","text":"Extra"}`, 1), "columns"},
		{"missing point", strings.Replace(series, `,"value":-1`, "", 1), "value"},
		{"negative pie", strings.Replace(pie, `"value":1`, `"value":-1`, 1), "value"},
		{"mixed chart", strings.Replace(pie, `"type":"pie"`, `"type":"pie","series":[]`, 1), "series"},
		{"too many charts", fmt.Sprintf("%s,%s,%s", pie, series, pie), "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte("[" + tc.input + "]")
			var raw []map[string]any
			decoder := json.NewDecoder(strings.NewReader(string(input)))
			decoder.UseNumber()
			if err := decoder.Decode(&raw); err != nil {
				t.Fatal(err)
			}
			if err := ValidateRawBlocks(raw); (err != nil) != (tc.want != "") {
				t.Errorf("raw validation = %v", err)
			}
			blocks, err := DecodeBlocks(input)
			if err == nil {
				err = ValidateBlocks(blocks)
			}
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("validation = %v, want %q", err, tc.want)
			}
		})
	}
}
