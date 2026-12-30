package blockkit

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseRecordsPreservesOrderAndNumbers(t *testing.T) {
	first := dataRecord{
		keys:   []string{"suite", "count", "done"},
		fields: map[string]any{"suite": "Build", "count": json.Number("9007199254740993"), "done": true},
	}
	second := dataRecord{
		keys:   []string{"count", "suite", "done"},
		fields: map[string]any{"count": json.Number("-2.50e-3"), "suite": "Check", "done": false},
	}
	const object = `{"suite":"Build","count":9007199254740993,"done":true}`
	const rows = `[` + object + `,{"count":-2.50e-3,"suite":"Check","done":false}]`
	for _, tc := range []struct {
		input   string
		maxRows int
		want    []dataRecord
	}{
		{object, 0, []dataRecord{first}},
		{" \n" + rows + "\r\n", 2, []dataRecord{first, second}},
	} {
		got, err := parseRecords(tc.input, tc.maxRows)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parseRecords = %#v, %v, want %#v", got, err, tc.want)
		}
	}
}

func TestParseRecordsRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		maxRows     int
		want        string
	}{
		{"YAML", "private: 23\n", 0, "line 1, column 1"},
		{"bad syntax", "{\n  \"private\": 1,\n  }", 0, "line 3, column 3"},
		{"unicode column", `{"🍎":!}`, 0, "line 1, column 6"},
		{"trailing object", `{"a":1} {"b":2}`, 0, "line 1, column 9"},
		{"trailing garbage", `[{"a":1}]private`, 1, "line 1, column 10"},
		{"UTF-8", "{\"a\":\"\xff\"}", 0, "UTF-8"},
		{"missing", "", 0, "line 1, column 1"},
		{"object required", `[{"a":1}]`, 0, "object"},
		{"array required", `{"a":1}`, 1, "array"},
		{"empty object", `{}`, 0, "empty"},
		{"empty array", `[]`, 2, "empty"},
		{"empty row", `[{"a":1},{}]`, 2, "row 2"},
		{"row limit", `[{"a":1},{"b":2}]`, 1, "at most 1"},
		{"scalar row", `[{"a":1},false]`, 2, "row 2"},
		{"duplicate", `{"private":1,"private":2}`, 0, "duplicate"},
		{"escaped duplicate", `[{"a":1,"\u0061":2}]`, 2, "duplicate"},
		{"blank key", `{" \t ":"private"}`, 0, "blank"},
		{"null", `{"a":null}`, 0, "field 1"},
		{"array value", `{"a":1,"b":[1]}`, 0, "field 2"},
		{"object value", `[{"a":{"private":1}}]`, 2, "field 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseRecords(tc.input, tc.maxRows)
			if got != nil || err == nil || !strings.Contains(err.Error(), "JSON") || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
				t.Errorf("parseRecords = %#v, %v, want safe JSON error containing %q", got, err, tc.want)
			}
		})
	}
}
