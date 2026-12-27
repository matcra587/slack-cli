package output_test

import (
	"strings"
	"testing"

	"github.com/gechr/clog"

	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
)

func TestOutputModeSelection(t *testing.T) {
	tests := []struct {
		name  string
		flags clioutput.OutputFlags
		tty   bool
		agent bool
		want  clioutput.RenderMode
	}{
		{name: "tty defaults to plain", tty: true, want: clioutput.RenderModePlain},
		{name: "non tty defaults to json", want: clioutput.RenderModeEnvelope},
		{name: "agent defaults to json", tty: true, agent: true, want: clioutput.RenderModeEnvelope},
		{name: "json wins", flags: clioutput.OutputFlags{Output: clioutput.OutputJSON}, tty: true, want: clioutput.RenderModeEnvelope},
		{name: "human wins", flags: clioutput.OutputFlags{Output: clioutput.OutputHuman}, agent: true, want: clioutput.RenderModePlain},
		{name: "compact wins", flags: clioutput.OutputFlags{Output: clioutput.OutputCompact}, tty: true, want: clioutput.RenderModeCompact},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.flags.Resolve(tt.tty, tt.agent)
			if got != tt.want {
				t.Fatalf("Resolve() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOptionalHumanFieldsPreserveExplicitZero(t *testing.T) {
	var out strings.Builder
	logger, _ := clioutput.BuildBaseLoggers(&out, &strings.Builder{}, clog.ColorNever)
	event := logger.Info()
	clioutput.AddBoolField(event, "present_false", new(bool))
	clioutput.AddIntField(event, "present_zero", new(int))
	clioutput.AddBoolField(event, "missing_bool", nil)
	clioutput.AddIntField(event, "missing_int", nil)
	event.Msg("Result")
	if got := out.String(); !strings.Contains(got, "present_false=false") || !strings.Contains(got, "present_zero=0") || strings.Contains(got, "missing_") {
		t.Fatalf("unexpected optional field output: %q", got)
	}
}
