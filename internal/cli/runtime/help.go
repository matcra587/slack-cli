package runtime

import (
	"os"

	"github.com/charmbracelet/colorprofile"
	cobracli "github.com/gechr/clib/cli/cobra"
	"github.com/gechr/clib/help"
	"github.com/gechr/clog"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/spf13/cobra"
)

// HelpFunc keeps clib's automatic terminal detection unless the selected output requires an explicit profile.
func (r *RootRuntime) HelpFunc(sections func(*cobra.Command) []help.Section) func(*cobra.Command, []string) {
	auto := cobracli.HelpFunc(r.HelpRenderer, sections)
	return func(cmd *cobra.Command, args []string) {
		mode, _ := cmd.Root().PersistentFlags().GetString("output")
		color := r.EffectiveColorMode()
		if mode == clioutput.OutputJSON || mode == clioutput.OutputCompact {
			color = clog.ColorNever
		}
		if color == clog.ColorAuto {
			auto(cmd, args)
			return
		}
		profile := colorprofile.NoTTY
		if color == clog.ColorAlways {
			profile = colorprofile.TrueColor
		}
		writer := &colorprofile.Writer{Forward: cmd.OutOrStdout(), Profile: profile}
		content := help.Apply(sections(cmd), help.WithDescriptionOnLongHelp(os.Args), help.WithExamplesOnLongHelp(os.Args))
		_ = r.HelpRenderer.Render(writer, content)
	}
}
