// Package status implements the `slick status` cobra command tree for
// setting and clearing the authenticated user's Slack custom status.
package status

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gechr/clog"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	cliscope "github.com/matcra587/slack-cli/internal/cli/scope"
	slackclient "github.com/matcra587/slack-cli/internal/cli/slackclient"
	"github.com/matcra587/slack-cli/internal/config"
	"github.com/spf13/cobra"
)

type statusCommandData struct {
	Text       string `json:"text,omitempty"`
	Emoji      string `json:"emoji,omitempty"`
	Expiration int64  `json:"expiration,omitempty"`
	DryRun     bool   `json:"dry_run,omitempty"`
}

var _ clioutput.PlainRenderer = statusCommandData{}

func (d statusCommandData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	event := c.ResultEvent(command).
		When(d.Expiration > 0, func(e *clog.Event) {
			e.Int64("expiration", d.Expiration)
		}).
		Bool("dry_run", d.DryRun).
		Str("text", clioutput.TerminalField(d.Text)).
		Str("emoji", clioutput.TerminalField(d.Emoji))
	event.Msg(clioutput.MutationLabel(command, d.DryRun))
	return nil
}

type statusSetOptions struct {
	Text      string
	Emoji     string
	ExpiresIn time.Duration
	Until     string
}

// NewCommand returns the `slick status` parent command.
func NewCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	statusCmd := &cobra.Command{
		Use:          "status",
		Short:        "Set or clear Slack status",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	var setOpts statusSetOptions
	setCmd := &cobra.Command{
		Use:          "set [text] [emoji]",
		PreRunE:      runtime.RejectBlankFlags("until"),
		Short:        "Set Slack status",
		Args:         cobra.MaximumNArgs(2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if setOpts.Text == "" && len(args) > 0 {
				setOpts.Text = args[0]
			}
			if setOpts.Emoji == "" && len(args) > 1 {
				setOpts.Emoji = args[1]
			}
			return runStatusSet(cmd, runtime, setOpts, cliruntime.DryRun(cmd))
		},
	}
	setCmd.Flags().StringVarP(&setOpts.Text, "text", "t", "", "Status text")
	setCmd.Flags().StringVarP(&setOpts.Emoji, "emoji", "e", "", "Status emoji")
	setCmd.Flags().DurationVarP(&setOpts.ExpiresIn, "expires-in", "x", 0, "Status expiration duration")
	setCmd.Flags().StringVarP(&setOpts.Until, "until", "U", "", "Status expiration time")

	clearCmd := &cobra.Command{
		Use:          "clear",
		Short:        "Clear Slack status",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStatusClear(cmd, runtime, cliruntime.DryRun(cmd))
		},
	}

	statusCmd.AddCommand(setCmd)
	statusCmd.AddCommand(clearCmd)
	return statusCmd
}

func runStatusSet(cmd *cobra.Command, runtime *cliruntime.RootRuntime, opts statusSetOptions, dryRun bool) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	text := strings.TrimSpace(opts.Text)
	emoji := normalizeStatusEmoji(opts.Emoji)
	if text == "" && emoji == "" {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("status text or emoji is required"))
	}
	now := ctx.Now()
	if runtime.Now == nil {
		now = now.In(time.Local)
	}
	expiration, err := parseStatusExpiration(now, opts.ExpiresIn, opts.Until)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}
	return mutateSlackStatus(cmd, runtime, ctx, profile, text, emoji, expiration, dryRun, "status.set")
}

func runStatusClear(cmd *cobra.Command, runtime *cliruntime.RootRuntime, dryRun bool) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	return mutateSlackStatus(cmd, runtime, ctx, profile, "", "", 0, dryRun, "status.clear")
}

func mutateSlackStatus(cmd *cobra.Command, runtime *cliruntime.RootRuntime, ctx *clioutput.CommandContext, profile config.WorkspaceProfile, text, emoji string, expiration int64, dryRun bool, command string) error {
	data := statusCommandData{Text: text, Emoji: emoji, Expiration: expiration, DryRun: dryRun}
	if dryRun {
		return ctx.WriteResult(command, data)
	}
	if profile.TokenType != config.TokenTypeUser {
		return clioutput.WriteCommandError(ctx, clioutput.AuthCLIError("status requires a user token with users.profile:write"))
	}
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
	}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("users.profile:write")); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	if err := client.SetUserCustomStatusContext(cmd.Context(), text, emoji, expiration); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	return ctx.WriteResult(command, data)
}

func normalizeStatusEmoji(value string) string {
	value = strings.Trim(strings.TrimSpace(value), ":")
	if value == "" {
		return ""
	}
	return ":" + value + ":"
}

func parseStatusExpiration(now time.Time, expiresIn time.Duration, until string) (int64, error) {
	until = strings.TrimSpace(until)
	if expiresIn != 0 && until != "" {
		return 0, errors.New("expires-in and until are mutually exclusive")
	}
	if expiresIn < 0 {
		return 0, errors.New("expires-in must be positive")
	}
	if expiresIn == 0 && (until == "" || until == "0") {
		return 0, nil
	}
	expiration := now.Add(expiresIn).Unix()
	if until != "" {
		var err error
		expiration, err = parseStatusUntil(now, until)
		if err != nil {
			return 0, err
		}
	}
	if expiration <= now.Unix() || expiration <= 0 {
		return 0, errors.New("status expiration must be a future Unix second")
	}
	return expiration, nil
}

func parseStatusUntil(now time.Time, until string) (int64, error) {
	if after, ok := strings.CutPrefix(until, "+"); ok {
		duration, err := time.ParseDuration(after)
		if err != nil {
			return 0, errors.New("until relative duration is invalid")
		}
		return now.Add(duration).Unix(), nil
	}
	if unix, err := strconv.ParseInt(until, 10, 64); err == nil {
		return unix, nil
	}
	if parsed, err := time.Parse(time.RFC3339, until); err == nil {
		return parsed.Unix(), nil
	}
	for _, layout := range []string{"15:04", "15:04:05"} {
		clock, err := time.ParseInLocation(layout, until, now.Location())
		if err != nil {
			continue
		}
		parsed := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, now.Location())
		if !parsed.After(now) {
			parsed = parsed.AddDate(0, 0, 1)
		}
		return parsed.Unix(), nil
	}
	return 0, errors.New("until must be +duration, Unix timestamp, RFC3339, or HH:MM")
}
