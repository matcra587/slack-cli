package output_test

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/gechr/clog"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/matcra587/slack-cli/internal/testutil"
	"golang.org/x/sys/unix"
)

func TestHumanResultPreservesRealTerminalDetectionAndWidth(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "")
	t.Setenv("TTY_FORCE", "")
	for _, mode := range []clog.ColorMode{clog.ColorNever, clog.ColorAlways, clog.ColorAuto} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			testHumanTerminal(t, mode, 52, false)
		})
	}
}

func TestHumanAutoColorFollowsTerminal(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "")
	t.Setenv("TTY_FORCE", "")
	t.Setenv("COLORTERM", "")
	for _, term := range []string{"xterm-256color", "dumb"} {
		t.Run(term, func(t *testing.T) {
			t.Setenv("TERM", term)
			stdout, readOut := testutil.NewTerminal(t)
			stderr, readErr := testutil.NewTerminal(t)
			outlog, errlog := clioutput.BuildBaseLoggers(stdout, stderr, clog.ColorAuto)
			c := &clioutput.CommandContext{
				Mode: clioutput.RenderModePlain, ColorMode: clog.ColorAuto, IsTTY: true,
				Stdout: stdout, Stderr: stderr, StdoutLog: outlog, StderrLog: errlog,
			}
			if err := c.WriteResult("synthetic", healthyHumanResult{}); err != nil {
				t.Fatal(err)
			}
			rows := []clioutput.Message{{TS: "1746284582.123456", Text: new("Review complete")}}
			if err := c.WriteMessages("history.list", rows, &clioutput.Pagination{HasMore: true}); err != nil {
				t.Fatal(err)
			}
			problem := clioutput.ValidationCLIError("Invalid input")
			if code := c.WriteError(problem); code != problem.ExitCode {
				t.Fatalf("error exit %d, want %d", code, problem.ExitCode)
			}
			out, diagnostic := readOut(), readErr()
			_, noColor := os.LookupEnv("NO_COLOR")
			wantColor := term != "dumb" && !noColor
			checkLineColor(t, out, "Result ready", wantColor)
			checkLineColor(t, out, "has_more", wantColor)
			checkLineColor(t, diagnostic, "Invalid input", wantColor)
			if !wantColor && (ansi.Strip(out) != out || c.HyperlinkText("Review") != "Review") {
				t.Error("table or hyperlink added styling to a plain terminal")
			}
		})
	}
}

func checkLineColor(t *testing.T, text, marker string, want bool) {
	t.Helper()
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(ansi.Strip(line), marker) {
			if strings.Contains(line, "\x1b[") != want {
				t.Errorf("%s: want color=%t, got %q", marker, want, line)
			}
			return
		}
	}
	t.Errorf("missing %q", marker)
}

func TestFullSearchPreservesTerminalText(t *testing.T) {
	for _, mode := range []clog.ColorMode{clog.ColorNever, clog.ColorAlways} {
		for _, width := range []uint16{40, 80, 120} {
			t.Run(fmt.Sprintf("%v/%d", mode, width), func(t *testing.T) { testHumanTerminal(t, mode, width, true) })
		}
	}
}

func testHumanTerminal(t *testing.T, mode clog.ColorMode, width uint16, full bool) {
	t.Helper()
	slave, read := testutil.NewTerminal(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: width}); err != nil {
		t.Fatal(err)
	}
	var diagnostic bytes.Buffer
	outlog, errlog := clioutput.BuildBaseLoggers(slave, &diagnostic, mode)
	// If the wrapper loses terminal detection, this policy wrongly suppresses
	// Info result events. This is a real terminal even with color disabled.
	outlog.SetNonTTYLevel(clog.LevelWarn)
	c := &clioutput.CommandContext{Mode: clioutput.RenderModePlain, Stdout: slave, Stderr: &diagnostic, StdoutLog: outlog, StderrLog: errlog, ColorMode: mode, IsTTY: true}
	result := &terminalHumanResult{full: full}
	if err := c.WriteResult("synthetic", result); err != nil {
		t.Fatal(err)
	}
	if !result.terminal || result.width != int(width) {
		t.Fatalf("got terminal=%t width=%d, want a %d-column terminal", result.terminal, result.width, width)
	}
	if result.colorsDisabled != outlog.Output().ColorsDisabled() {
		t.Errorf("wrapped colors disabled=%t, original=%t", result.colorsDisabled, outlog.Output().ColorsDisabled())
	}
	visible := ansi.Strip(read())
	for line := range strings.SplitSeq(visible, "\n") {
		if !full && ansi.StringWidth(strings.TrimSuffix(line, "\r")) > int(width) {
			t.Fatal("terminal table exceeded the actual terminal width")
		}
	}
	if full {
		for _, fragment := range []string{"#release", "C456", "U123", "1746284582.123456", "first-end", "second-end", "👋", "second line"} {
			if strings.Count(visible, fragment) != 1 {
				t.Errorf("missing or repeated %q", fragment)
			}
		}
		if !strings.Contains(visible, "TS") || !strings.Contains(visible, "CHANNEL") || !strings.Contains(visible, "USER") || !strings.Contains(visible, "TEXT") {
			t.Error("missing search headers")
		}
		if strings.Count(visible, "界") != 150 || strings.Contains(visible, strings.Repeat(" ", 100)) {
			t.Error("full search lost text")
		}
		return
	}
	if !strings.Contains(visible, "Terminal result") || !strings.Contains(visible, "Review") || diagnostic.Len() != 0 {
		t.Fatal("terminal output was suppressed or lost its table")
	}
}

type terminalHumanResult struct {
	full           bool
	terminal       bool
	width          int
	colorsDisabled bool
}

func (d *terminalHumanResult) WritePlain(c *clioutput.CommandContext, _ string, _ *clioutput.Pagination) error {
	output := c.StdoutLogger().Output()
	d.terminal, d.width = output.IsTTY(), output.Width()
	d.colorsDisabled = output.ColorsDisabled()
	if d.full {
		return c.WriteSearch("lookup.messages", "result", []clioutput.SearchMessage{
			{TS: "1746284582.123456", Channel: clioutput.SearchChannel{ID: "C123", Name: "release"}, User: "U123", Text: "👋\nsecond line\n" + strings.Repeat("界", 150) + " first-end"},
			{TS: "1746284582.123457", Channel: clioutput.SearchChannel{ID: "C456"}, User: "U456", Text: "another result second-end"},
		}, nil, true, nil)
	}
	c.StdoutLogger().Info().Msg("Terminal result")
	return c.WriteMessageTable([]clioutput.Message{{TS: "1746284582.123456", Text: new(strings.Repeat("Review ", 30))}})
}
