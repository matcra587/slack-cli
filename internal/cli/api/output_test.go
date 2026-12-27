package api

import (
	"bytes"
	"testing"

	"github.com/matcra587/slack-cli/internal/cli/output"
)

func TestSavedResponsePathIsSingleLine(t *testing.T) {
	var out bytes.Buffer
	data := CallData{OutputFile: "report\n\x1b[73m\u202e.json"}
	if err := data.WritePlain(&output.CommandContext{Stdout: &out}, "api.call", nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Saved response to report\\n\\x1b[73m\\u202e.json\n" {
		t.Fatal("unsafe saved response path")
	}
}
