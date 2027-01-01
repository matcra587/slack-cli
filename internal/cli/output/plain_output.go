package output

import (
	"io"
	"maps"
	"strconv"

	"github.com/gechr/clog"
)

// Clog events do not return destination errors. A renderer can mix events
// and direct writes, so both must stop at the same first failure.
func (c *CommandContext) withPlainOutput(render func(*CommandContext) error) error {
	destination := &plainResultWriter{dst: c.OutWriter()}
	child := *c
	child.Stdout = destination.writer()
	child.StdoutLog = c.plainLogger(c.StdoutLogger(), child.Stdout)
	if err := render(&child); err != nil {
		return err
	}
	if destination.err != nil {
		return c.outputFailure()
	}
	return nil
}

type plainResultWriter struct {
	dst io.Writer
	err error
}

func (w *plainResultWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.dst.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		w.err = err
	}
	return n, err
}

func (c *CommandContext) writePlainError(cliErr CLIError) int {
	destination := &plainResultWriter{dst: c.StderrLogger().Output().Writer()}
	logger := c.plainLogger(c.StderrLogger(), destination.writer())
	event := logger.Error().Str("type", cliErr.Type).Int("exit_code", cliErr.ExitCode)
	if cliErr.RetryAfterSeconds != nil {
		event = event.Str("retry_after_seconds", strconv.Itoa(*cliErr.RetryAfterSeconds))
	}
	details := cliErr.Details
	action, _ := details["action"].(string)
	if action != "" {
		details = maps.Clone(details)
		delete(details, "action")
		delete(details, "needed")
		delete(details, "needed_match")
	}
	event = AddCLIErrorDetails(event, details)
	event.Msg(TerminalField(cliErr.Message))
	if action != "" {
		_, _ = io.WriteString(destination, "  "+TerminalField(action)+"\n")
	}
	if destination.err != nil {
		// The diagnostic destination itself failed. Do not retry it or place a
		// human error on stdout; the process exit remains available to the caller.
		return ExitCodeIO
	}
	return cliErr.ExitCode
}

// Fd preserves terminal detection and dimensions through the write observer.
// Non-file writers use the same invalid descriptor as Clog's own Output.
func (w *plainResultWriter) Fd() uintptr {
	if file, ok := w.dst.(interface{ Fd() uintptr }); ok {
		return file.Fd()
	}
	return ^uintptr(0)
}

// Color profile detection requires a terminal file (Read, Write, Close and Fd).
// Expose the underlying file's extra methods while keeping Write on the observer.
func (w *plainResultWriter) writer() io.Writer {
	if file, ok := w.dst.(io.ReadCloser); ok {
		return struct {
			*plainResultWriter
			io.ReadCloser
		}{w, file}
	}
	return w
}

func (c *CommandContext) plainLogger(source *clog.Logger, dst io.Writer) *clog.Logger {
	output := source.Output()
	mode := c.ColorMode
	if output.ColorsDisabled() {
		mode = clog.ColorNever
	} else if mode == clog.ColorAuto && !output.IsTTY() {
		mode = clog.ColorAlways
	}
	logger := source.With().Logger()
	logger.SetOutput(clog.NewOutput(dst, mode))
	return logger
}

// WriteToStdout captures failures from renderers whose callbacks cannot return
// errors. It preserves terminal identity and stops after the first failure.
func (c *CommandContext) WriteToStdout(render func(io.Writer)) error {
	destination := &plainResultWriter{dst: c.OutWriter()}
	render(destination.writer())
	if destination.err != nil {
		return c.outputFailure()
	}
	return nil
}
