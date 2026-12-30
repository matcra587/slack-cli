package completion

import (
	"bytes"
	"os"
	"path/filepath"

	xos "github.com/gechr/x/os"
	"github.com/gechr/x/shell"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	"github.com/matcra587/slack-cli/internal/localfile"
	"github.com/spf13/cobra"
)

func installScript(cmd *cobra.Command, runtime *cliruntime.RootRuntime, sh string) error {
	if sh == "" {
		sh = shell.Fish
	}
	if err := cmd.Context().Err(); err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	if err := validateCompletionShell(sh); err != nil {
		return err
	}
	var script bytes.Buffer
	if err := Generator(cmd.Root()).Print(&script, sh); err != nil {
		return err
	}
	path, err := completionFile(sh)
	if err != nil {
		return installFailure(runtime, path, false)
	}
	if cliruntime.DryRun(cmd) {
		if _, _, err := localfile.WriteTarget(path, false); err != nil {
			return installFailure(runtime, path, false)
		}
		return writeCompletionAction(cmd, runtime, completionAction{Action: "install", Shell: sh, Path: path, DryRun: true, WouldChange: true})
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return installFailure(runtime, path, false)
	}
	destination, mode, err := localfile.WriteTarget(path, true)
	if err != nil {
		return installFailure(runtime, path, false)
	}
	if err := cmd.Context().Err(); err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	if err := xos.AtomicWrite(destination, script.Bytes(), mode&^0o022, xos.WithNoFollow()); err != nil {
		// A directory-sync failure can happen after publication. Never retry it.
		return installFailure(runtime, path, true)
	}
	return writeCompletionAction(cmd, runtime, completionAction{Action: "install", Shell: sh, Path: path, Changed: true})
}

func installFailure(runtime *cliruntime.RootRuntime, path string, mayHaveChanged bool) error {
	return completionFailure(runtime, "install", path, mayHaveChanged)
}

// Keep the six destinations used by pinned clib, including shells whose
// completion file layout is not provided by x/shell.CompletionFile.
func completionFile(sh string) (string, error) {
	switch sh {
	case shell.Pwsh, shell.Elvish:
		dir, err := shell.ConfigDir()
		if err != nil {
			return "", err
		}
		if sh == shell.Pwsh {
			return filepath.Join(dir, "powershell", "completions", "slick.ps1"), nil
		}
		return filepath.Join(dir, "elvish", "lib", "completions", "slick.elv"), nil
	default:
		return shell.CompletionFile("slick", sh)
	}
}
