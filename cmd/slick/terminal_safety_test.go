package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gechr/clog"
	cliconfig "github.com/matcra587/slack-cli/internal/cli/config"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/matcra587/slack-cli/internal/config"
)

func TestTerminalSafety(t *testing.T) {
	const payload = "你好👩‍💻\x1b[73m\n\r\u202eend"
	for _, color := range []clog.ColorMode{clog.ColorAuto, clog.ColorNever, clog.ColorAlways} {
		var out, diagnostic bytes.Buffer
		sl, el := clioutput.BuildBaseLoggers(&out, &diagnostic, color)
		c := &clioutput.CommandContext{Mode: clioutput.RenderModePlain, Stdout: &out, Stderr: &diagnostic, StdoutLog: sl, StderrLog: el, ColorMode: color}
		data := cliconfig.PathData{Path: payload}
		if err := c.WriteResult("config.path", data); err != nil {
			t.Fatal(err)
		}
		c.WriteError(clioutput.ValidationCLIError(payload).WithDetails(map[string]any{
			"field\u202e": payload,
			"paths":       []string{payload},
		}))
		for _, s := range []string{out.String(), diagnostic.String()} {
			if strings.ContainsAny(strings.TrimSuffix(s, "\n"), "\n\r\u202e") || strings.Contains(s, "\x1b[73m") ||
				!strings.Contains(s, "你好👩") || !strings.Contains(s, "💻") || !strings.Contains(s, "\\n") {
				t.Errorf("unsafe or missing text in color mode %v", color)
			}
		}
		out.Reset()
		if err := c.WriteWorkspaceTable([]config.WorkspaceProfile{{Name: payload}}); err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(out.String(), "\r\u202e") || strings.Contains(out.String(), "\x1b[73m") || !strings.Contains(out.String(), "你好👩‍💻") {
			t.Error("unsafe or missing table text")
		}
		c.Mode = clioutput.RenderModeEnvelope
		out.Reset()
		if err := c.WriteResult("config.path", data); err != nil {
			t.Fatal(err)
		}
		var envelope struct{ Data cliconfig.PathData }
		if json.Unmarshal(out.Bytes(), &envelope) != nil || envelope.Data.Path != payload {
			t.Error("machine path changed")
		}
	}
}
