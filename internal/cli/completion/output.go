package completion

import (
	"os"
	"strings"

	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
)

// completionOutput retains the first write failure across clib's void callback.
// A new callback invocation resets it so explicitly retried operations recover.
type completionOutput struct {
	runtime *cliruntime.RootRuntime
	command *clioutput.CommandContext
	err     error
}

func (o *completionOutput) reset() {
	runtime := o.runtime
	if runtime == nil {
		runtime = &cliruntime.RootRuntime{}
	}
	stdout, stderr := runtime.Stdout, runtime.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	outlog, errlog := clioutput.BuildBaseLoggers(stdout, stderr, runtime.EffectiveColorMode())
	o.command = &clioutput.CommandContext{Stdout: stdout, Stderr: stderr, StdoutLog: outlog, StderrLog: errlog, ColorMode: runtime.EffectiveColorMode()}
	o.err = nil
}

func (o *completionOutput) print(shell, value, description string) {
	if o.err != nil || value == "" || strings.IndexFunc(value, clioutput.UnsafeTerminalRune) >= 0 {
		return
	}
	line := value
	if shell == "fish" && description != "" {
		line += "\t" + strings.Map(func(r rune) rune {
			if clioutput.UnsafeTerminalRune(r) {
				return ' '
			}
			return r
		}, description)
	}
	o.err = o.command.WriteString(line)
}
