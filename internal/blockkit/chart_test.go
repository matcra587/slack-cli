package blockkit

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChartData(t *testing.T) {
	const simple = `{"Zulu":2,"Alpha":3.5}`
	const rows = `[{"label":"Mon","Passed":12,"Failed":-1},{"Failed":0,"label":"Tue","Passed":15}]`
	for _, kind := range []string{"pie", "bar", "line", "area"} {
		t.Run(kind, func(t *testing.T) {
			block, err := NewChart(simple, "Deployments", kind)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateBlocks([]Block{block}); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(block)
			if err != nil || !strings.Contains(string(data), `"type":"`+kind+`"`) {
				t.Fatalf("chart = %s, err = %v", data, err)
			}
			want := "Deployments\nValue\nZulu: 2\nAlpha: 3.5"
			if kind == "pie" {
				want = "Deployments\nZulu: 2\nAlpha: 3.5"
			}
			if got := StaticBlockText(block); got != want {
				t.Fatalf("chart = %q, want %q", got, want)
			}
			if kind != "pie" {
				multi, err := NewChart(rows, "Checks", kind)
				if err != nil {
					t.Fatal(err)
				}
				if err := ValidateBlocks([]Block{multi}); err != nil {
					t.Fatal(err)
				}
				if got := StaticBlockText(multi); got != "Checks\nPassed\nMon: 12\nTue: 15\nFailed\nMon: -1\nTue: 0" {
					t.Fatalf("series do not match row labels: %s", got)
				}
			}
		})
	}
}

func TestChartRejectsInvalidData(t *testing.T) {
	for _, tc := range []struct{ name, kind, input, want string }{
		{"unknown", "dot", `{"a":1}`, "pie"},
		{"numeric string", "pie", `{"a":"3"}`, "number"},
		{"boolean", "bar", `{"a":true}`, "number"},
		{"zero pie", "pie", `{"a":0}`, "positive"},
		{"precision loss", "line", `{"a":9007199254740993}`, "precision"},
		{"overflow", "area", `{"a":1e500}`, "precision"},
		{"missing label", "line", `[{"Count":1}]`, "label"},
		{"no series", "bar", `[{"label":"A"}]`, "series"},
		{"blank label", "line", `[{"label":"  ","Count":1}]`, "label"},
		{"missing series", "area", `[{"label":"A","Count":1},{"label":"B","Other":1}]`, "row 2"},
		{"duplicate labels", "bar", `[{"label":"A","Count":1},{"label":"A","Count":2}]`, "unique"},
		{"mixed types", "line", `[{"label":"A","Count":1},{"label":"B","Count":"2"}]`, "row 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := NewChart(tc.input, "Data", tc.kind)
			if err == nil {
				err = ValidateBlocks([]Block{b})
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
