package blockkit

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestNewDataTable(t *testing.T) {
	const rows = `[{"Suite":"Build","Passed":0.10,"Ready":true},{"Ready":false,"Suite":"Lint","Passed":-2}]`
	block, err := NewDataTable(rows, "Checks", 1)
	if err != nil {
		t.Fatal(err)
	}
	assertDisplayJSON(t, block, `{
        "type":"data_table","caption":"Checks","page_size":1,"rows":[
            [{"type":"raw_text","text":"Suite"},{"type":"raw_text","text":"Passed"},{"type":"raw_text","text":"Ready"}],
            [{"type":"raw_text","text":"Build"},{"type":"raw_number","text":"0.10","value":0.1},{"type":"raw_text","text":"true"}],
            [{"type":"raw_text","text":"Lint"},{"type":"raw_number","text":"-2","value":-2},{"type":"raw_text","text":"false"}]
        ]}`)
}

func TestNewCard(t *testing.T) {
	const data = `{"body":"Ready <!here>","subtitle":"Build","subtext":"Today","image_url":"https://example.org/build.png","alt_text":"Build graph"}`
	block, err := NewCard(data, "Checks")
	if err != nil {
		t.Fatal(err)
	}
	assertDisplayJSON(t, block, `{
        "type":"card","title":{"type":"plain_text","text":"Checks","emoji":false},
        "subtitle":{"type":"plain_text","text":"Build","emoji":false},
        "body":{"type":"plain_text","text":"Ready <!here>","emoji":false},
        "subtext":{"type":"plain_text","text":"Today","emoji":false},
        "hero_image":{"type":"image","image_url":"https://example.org/build.png","alt_text":"Build graph"}
    }`)
}

func assertDisplayJSON(t *testing.T, block Block, want string) {
	t.Helper()
	if err := ValidateBlocks([]Block{block}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected any
	if json.Unmarshal(raw, &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Errorf("got %s, want %s", raw, want)
	}
}

func TestTableShortcutValidation(t *testing.T) {
	const row = `[{"A":1}]`
	columns := func(count int) string {
		fields := make([]string, count)
		for i := range fields {
			fields[i] = `"column` + strconv.Itoa(i) + `":1`
		}
		return `[{` + strings.Join(fields, ",") + `}]`
	}
	for _, tc := range []struct {
		name, input, title string
		size               int
		want               string
	}{
		{"page omitted", row, "Title", 0, ""},
		{"max page", row, "Title", 100, ""},
		{"blank title", row, " ", 1, "--title"},
		{"page low", row, "Title", -1, "--page-size"},
		{"page high", row, "Title", 101, "--page-size"},
		{"blank text", `[{"A":" "}]`, "Title", 1, "row 1"},
		{"missing column", `[{"A":1,"B":2},{"A":2}]`, "Title", 1, "row 2"},
		{"different column", `[{"A":1},{"B":1}]`, "Title", 1, "row 2"},
		{"number as text", `[{"A":1},{"A":"2"}]`, "Title", 1, "column 1"},
		{"boolean as text", `[{"A":true},{"A":"true"}]`, "Title", 1, "column 1"},
		{"precision", `[{"A":9007199254740993}]`, "Title", 1, "precision"},
		{"overflow", `[{"A":1e999}]`, "Title", 1, "precision"},
		{"max columns", columns(20), "Title", 1, ""},
		{"too many columns", columns(21), "Title", 1, "20"},
		{"max rows", `[` + strings.Repeat(`{"A":1},`, 199) + `{"A":1}]`, "Title", 1, ""},
		{"too many rows", `[` + strings.Repeat(`{"A":1},`, 200) + `{"A":1}]`, "Title", 1, "200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			block, err := NewDataTable(tc.input, tc.title, tc.size)
			if err == nil {
				err = ValidateBlocks([]Block{block})
			}
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCardShortcutValidation(t *testing.T) {
	for _, tc := range []struct{ name, input, title, want string }{
		{"title", `{"title":"Ready"}`, "", ""},
		{"body", `{"body":"Ready"}`, "", ""},
		{"no content", `{"subtitle":"Build"}`, "", "title"},
		{"duplicate title", `{"title":"Build"}`, "Checks", "--title"},
		{"unknown field", `{"private-name":"private-data"}`, "Checks", "field"},
		{"blank field", `{"body":" "}`, "Checks", "string"},
		{"number", `{"title":1}`, "", "string"},
		{"missing image", `{"alt_text":"Graph"}`, "Checks", "image_url"},
		{"missing alt", `{"image_url":"https://example.org/i.png"}`, "Checks", "alt_text"},
		{"local", `{"image_url":"https://abc.local/","alt_text":"Graph"}`, "", "HTTPS"},
		{"http", `{"image_url":"http://example.org/i.png","alt_text":"Graph"}`, "", "HTTPS"},
		{"userinfo", `{"image_url":"https://private-data@example.org/","alt_text":"Graph"}`, "", "HTTPS"},
		{"long body", `{"body":"` + strings.Repeat("✓", 201) + `"}`, "", "200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			block, err := NewCard(tc.input, tc.title)
			if err == nil {
				err = ValidateBlocks([]Block{block})
			}
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-")) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}
