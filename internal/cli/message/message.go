package message

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/gechr/clog"
	xfilepath "github.com/gechr/x/filepath"
	xstrings "github.com/gechr/x/strings"
	"github.com/matcra587/slack-cli/internal/agent"
	"github.com/matcra587/slack-cli/internal/blockkit"
	"github.com/matcra587/slack-cli/internal/cli/cliutil"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	cliscope "github.com/matcra587/slack-cli/internal/cli/scope"
	slackclient "github.com/matcra587/slack-cli/internal/cli/slackclient"
	"github.com/matcra587/slack-cli/internal/cli/slackmeta"
	"github.com/matcra587/slack-cli/internal/config"
	slackgo "github.com/slack-go/slack"
	"github.com/spf13/cobra"
)

// SendData is the result type for message send and edit operations.
type SendData struct {
	Message     clioutput.Message              `json:"message"`
	Permalink   *string                        `json:"permalink,omitempty"`
	DryRun      bool                           `json:"dry_run,omitempty"`
	Attribution bool                           `json:"attribution"`
	ChannelRef  clioutput.SlackConversationRef `json:"-"`
}

var (
	_ clioutput.PlainRenderer  = SendData{}
	_ clioutput.ResultEnricher = SendData{}
)

func (d SendData) EnrichResult(c *clioutput.CommandContext) any {
	ref := d.ChannelRef
	if ref.ID == "" && d.Message.Channel != nil {
		ref.ID = *d.Message.Channel
	}
	c.EnrichMessageConversation(&d.Message, ref)
	return d
}

func (d SendData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	channel := ""
	if d.Message.Channel != nil {
		channel = *d.Message.Channel
	}
	ref := d.ChannelRef
	if ref.ID == "" {
		ref.ID = channel
	}
	event := c.ResultEventWithStyles(command, clioutput.EntityFieldStyle("channel", ref.ID))
	if d.Message.Channel != nil && showConversationField(ref) {
		event = clioutput.AddSlackConversationField(event, c, "channel", ref)
	}
	event = clioutput.AddSlackTimestampFields(event, d.Message.TS, c.Now()).
		Bool("dry_run", d.DryRun).
		When(clog.IsVerbose(), func(e *clog.Event) {
			e.Bool("attribution", d.Attribution)
			if d.Message.ThreadTS != nil {
				e.Str("thread_ts", clioutput.TerminalField(*d.Message.ThreadTS))
			}
		})
	if d.Permalink != nil {
		event = c.LinkField(event, "permalink", *d.Permalink, PermalinkText(*d.Permalink))
	}
	event.Msg(clioutput.MutationLabel(command, d.DryRun))
	return nil
}

// DeleteData is the result type for message delete operations.
type DeleteData struct {
	Channel                           string                         `json:"channel"`
	clioutput.SlackConversationFields                                // channel_name, channel_hr, channel_url
	TS                                string                         `json:"ts"`
	DryRun                            bool                           `json:"dry_run,omitempty"`
	ChannelRef                        clioutput.SlackConversationRef `json:"-"`
}

var (
	_ clioutput.PlainRenderer  = DeleteData{}
	_ clioutput.ResultEnricher = DeleteData{}
)

func (d DeleteData) EnrichResult(c *clioutput.CommandContext) any {
	ref := d.ChannelRef
	if ref.ID == "" {
		ref.ID = d.Channel
	}
	d.SlackConversationFields = c.SlackConversationFields(ref)
	return d
}

func (d DeleteData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	ref := d.ChannelRef
	if ref.ID == "" {
		ref.ID = d.Channel
	}
	event := c.ResultEventWithStyles(command, clioutput.EntityFieldStyle("channel", ref.ID))
	if showConversationField(ref) {
		event = clioutput.AddSlackConversationField(event, c, "channel", ref)
	}
	event = clioutput.AddSlackTimestampFields(event, d.TS, c.Now()).
		Bool("dry_run", d.DryRun)
	event.Msg(clioutput.MutationLabel(command, d.DryRun))
	return nil
}

func showConversationField(ref clioutput.SlackConversationRef) bool {
	return clioutput.ShouldShowSlackConversationField(ref, clog.IsVerbose())
}

// Source describes where the message body comes from.
type Source struct {
	Message string
	File    string
	Blocks  bool
}

type sendTarget struct {
	Channel string
	Users   []string
}

func (t sendTarget) previewChannel() string {
	if t.Channel != "" {
		return t.Channel
	}
	return strings.Join(t.Users, ",")
}

// NewCommand returns the "message" cobra command tree.
func NewCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	messageCmd := &cobra.Command{
		Use:          "message",
		Short:        "Manage Slack messages",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	var src Source
	var scheduleWhen string
	sendCmd := &cobra.Command{
		Use:   "send",
		Short: "Send a Slack message",
		Args:  cobra.NoArgs,
		Example: `  # Send a message to a channel
  $ slick message send --channel <channel-id-or-alias> --message <markdown> --output=json

  # Send a message from stdin
  $ printf '%s\n' "$body" | slick message send --channel <channel-id-or-alias> --file - --output=json

  # Send a direct message
  $ slick message send --user <user-id-or-slack-profile-email> --message <markdown> --output=json

  # Schedule a direct message
  $ slick message send --user <user-id-or-slack-profile-email> --message <markdown> --schedule 90m --output=json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("filename") {
				cmd.PrintErrln("Flag --filename has been deprecated, message bodies have no filename; use file upload --filename for attachments")
			}
			return runMessageSend(cmd, runtime, src, cliruntime.DryRun(cmd), scheduleWhen)
		},
	}
	sendCmd.Flags().StringVarP(&src.Message, "message", "m", "", "Message body")
	sendCmd.Flags().StringVarP(&src.File, "file", "f", "", "Read message body from file or - for stdin")
	sendCmd.Flags().StringP("channel", "c", "", "Channel ID, name, or alias")
	sendCmd.Flags().StringArrayP("user", "u", nil, "User ID, alias, or Slack-profile email for DM target; repeat or comma-separate for group DMs")
	sendCmd.Flags().StringP("filename", "N", "", "Deprecated compatibility option; message bodies have no filename")
	_ = sendCmd.Flags().MarkHidden("filename")
	sendCmd.Flags().BoolVarP(&src.Blocks, "blocks", "b", false, "Treat message source as raw Block Kit JSON")
	sendCmd.Flags().StringVarP(&scheduleWhen, "schedule", "s", "", "Schedule for future send: RFC3339, Go duration, or Unix seconds")
	cliruntime.RegisterAttributionFlags(sendCmd)
	sendCmd.MarkFlagsMutuallyExclusive("channel", "user")
	sendCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := cmd.ValidateFlagGroups(); err != nil {
			return writeRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
		}
		return nil
	}
	messageCmd.AddCommand(sendCmd)

	var editSrc Source
	editCmd := &cobra.Command{
		Use:          "edit",
		Short:        "Edit an owned Slack message",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMessageEdit(cmd, runtime, editSrc, cliruntime.DryRun(cmd))
		},
	}
	editCmd.Flags().StringP("channel", "c", "", "Channel ID, name, or alias")
	editCmd.Flags().StringP("timestamp", "t", "", "Message timestamp")
	editCmd.Flags().StringVarP(&editSrc.Message, "message", "m", "", "Message body")
	editCmd.Flags().StringVarP(&editSrc.File, "file", "f", "", "Read message body from file or - for stdin")
	editCmd.Flags().BoolVarP(&editSrc.Blocks, "blocks", "b", false, "Treat message source as raw Block Kit JSON")
	cliruntime.RegisterAttributionFlags(editCmd)
	messageCmd.AddCommand(editCmd)

	var force bool
	deleteCmd := &cobra.Command{
		Use:          "delete",
		Short:        "Delete an owned Slack message",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMessageDelete(cmd, runtime, cliruntime.DryRun(cmd), force)
		},
	}
	deleteCmd.Flags().StringP("channel", "c", "", "Channel ID, name, or alias")
	deleteCmd.Flags().StringP("timestamp", "t", "", "Message timestamp")
	deleteCmd.Flags().BoolVarP(&force, "force", "F", false, "Confirm deletion")
	messageCmd.AddCommand(deleteCmd)
	messageCmd.AddCommand(newScheduledCommand(runtime))

	return messageCmd
}

func runMessageSend(cmd *cobra.Command, runtime *cliruntime.RootRuntime, src Source, dryRun bool, scheduleWhen string) error {
	if strings.TrimSpace(scheduleWhen) != "" {
		return runScheduledMessageSend(cmd, runtime, src, dryRun, scheduleWhen)
	}

	ctx, profile, attribution, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return writeRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	if runtime.Config == nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("config is required"))
	}

	channel, _ := cmd.Flags().GetString("channel")
	users, _ := cmd.Flags().GetStringArray("user")
	target, err := resolveMessageSendTarget(profile, channel, users)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}

	content, err := ReadMessageSource(runtime.Stdin, src)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}
	blocks, err := ComposeBlocks(content, src.Blocks, attribution)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}
	if src.Blocks && len(blocks) == 0 {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("new messages require at least one block"))
	}

	result := SendData{Attribution: attribution.Enabled}
	if dryRun {
		result.Message = clioutput.Message{Type: "message", TS: "dry-run", Channel: cliutil.StringPtr(target.previewChannel()), Text: cliutil.StringPtr(strings.TrimSpace(content))}
		if src.Blocks {
			result.Message.Text = nil
			result.Message.Blocks = &slackgo.Blocks{BlockSet: blocks}
		}
		result.DryRun = true
		result.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), nil, runtime.CacheScope(profile), target.previewChannel())
	} else {
		client, err := slackclient.Client(cmd, profile, runtime)
		if err != nil {
			return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
		}
		if len(target.Users) > 0 {
			target.Channel, err = openMessageUserChannel(cmd.Context(), client, profile.TeamID, target.Users)
			if err != nil {
				return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
			}
		} else if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("chat:write")); err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		channel, ts, sent, err := client.PostMessageWithResponseContext(cmd.Context(), target.Channel, MessageOptions(content, blocks, src.Blocks)...)
		if err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		sent.Type = cliutil.FirstNonEmpty(sent.Type, "message")
		sent.Timestamp = cliutil.FirstNonEmpty(sent.Timestamp, ts)
		result.Message = clioutput.MessageFromSlack(sent, channel)
		result.Permalink = Permalink(cmd.Context(), client, channel, ts)
		result.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), client, runtime.CacheScope(profile), channel)
	}

	return ctx.WriteResult("message.send", result)
}

func runMessageEdit(cmd *cobra.Command, runtime *cliruntime.RootRuntime, src Source, dryRun bool) error {
	ctx, profile, attribution, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return writeRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	channel, _ := cmd.Flags().GetString("channel")
	channel = strings.TrimSpace(resolveAlias(profile, strings.TrimSpace(channel)))
	if channel == "" {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("channel is required"))
	}
	timestamp, _ := cmd.Flags().GetString("timestamp")
	timestamp = strings.TrimSpace(timestamp)
	if timestamp == "" {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("timestamp is required"))
	}
	content, err := ReadMessageSource(runtime.Stdin, src)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}
	blocks, err := ComposeBlocks(content, src.Blocks, attribution)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError(err.Error()))
	}
	fallbackText := strings.TrimSpace(content)
	if src.Blocks && len(blocks) == 0 {
		fallbackText = ""
	}
	result := SendData{Attribution: attribution.Enabled}
	if dryRun {
		result.Message = clioutput.Message{Type: "message", TS: timestamp, Channel: cliutil.StringPtr(channel), Text: cliutil.StringPtr(fallbackText)}
		if src.Blocks {
			result.Message.Text = nil
			result.Message.Blocks = &slackgo.Blocks{BlockSet: blocks}
		}
		result.DryRun = true
		result.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), nil, runtime.CacheScope(profile), channel)
	} else {
		client, err := slackclient.Client(cmd, profile, runtime)
		if err != nil {
			return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
		}
		if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("chat:write")); err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		respChannel, respTS, respText, err := client.UpdateMessageContext(cmd.Context(), channel, timestamp, MessageOptions(content, blocks, src.Blocks)...)
		if err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		result.Message = clioutput.Message{
			Type:    "message",
			TS:      cliutil.FirstNonEmpty(respTS, timestamp),
			Channel: cliutil.StringPtr(cliutil.FirstNonEmpty(respChannel, channel)),
			Text:    &respText,
		}
		result.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), client, runtime.CacheScope(profile), *result.Message.Channel)
	}
	return ctx.WriteResult("message.edit", result)
}

func runMessageDelete(cmd *cobra.Command, runtime *cliruntime.RootRuntime, dryRun, force bool) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return writeRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	channel, _ := cmd.Flags().GetString("channel")
	channel = strings.TrimSpace(resolveAlias(profile, strings.TrimSpace(channel)))
	if channel == "" {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("channel is required"))
	}
	timestamp, _ := cmd.Flags().GetString("timestamp")
	timestamp = strings.TrimSpace(timestamp)
	if timestamp == "" {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("timestamp is required"))
	}
	if !dryRun && !force {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("message delete requires --force unless --dry-run is used"))
	}
	if dryRun {
		data := DeleteData{Channel: channel, TS: timestamp, DryRun: true}
		data.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), nil, runtime.CacheScope(profile), channel)
		return ctx.WriteResult("message.delete", data)
	}
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
	}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("chat:write")); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	respChannel, respTS, err := client.DeleteMessageContext(cmd.Context(), channel, timestamp)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	data := DeleteData{
		Channel: cliutil.FirstNonEmpty(respChannel, channel),
		TS:      cliutil.FirstNonEmpty(respTS, timestamp),
	}
	data.ChannelRef = slackmeta.ResolveConversation(cmd.Context(), client, runtime.CacheScope(profile), data.Channel)
	return ctx.WriteResult("message.delete", data)
}

func resolveMessageSendTarget(profile config.WorkspaceProfile, channel string, users []string) (sendTarget, error) {
	channelInput := strings.TrimSpace(channel)
	channel = strings.TrimSpace(resolveAlias(profile, channelInput))
	if channelInput != "" && channel == "" {
		return sendTarget{}, errors.New("channel alias resolves to an empty target")
	}
	resolvedUsers, err := resolveUserTargets(profile, users)
	if err != nil {
		return sendTarget{}, err
	}
	switch {
	case channel == "" && len(resolvedUsers) == 0:
		channel = strings.TrimSpace(resolveAlias(profile, strings.TrimSpace(profile.DefaultChannel)))
		if channel == "" {
			return sendTarget{}, errors.New("--channel or --user is required")
		}
		return sendTarget{Channel: channel}, nil
	case channel != "" && len(resolvedUsers) > 0:
		return sendTarget{}, errors.New("--channel and --user are mutually exclusive")
	case channel != "":
		return sendTarget{Channel: channel}, nil
	}
	return sendTarget{Channel: strings.Join(resolvedUsers, ","), Users: resolvedUsers}, nil
}

func resolveExplicitMessageSendTarget(profile config.WorkspaceProfile, channel string, users []string) (sendTarget, error) {
	channelInput := strings.TrimSpace(channel)
	channel = strings.TrimSpace(resolveAlias(profile, channelInput))
	if channelInput != "" && channel == "" {
		return sendTarget{}, errors.New("channel alias resolves to an empty target")
	}
	resolvedUsers, err := resolveUserTargets(profile, users)
	if err != nil {
		return sendTarget{}, err
	}
	switch {
	case channel == "" && len(resolvedUsers) == 0:
		return sendTarget{}, errors.New("--channel or --user is required")
	case channel != "" && len(resolvedUsers) > 0:
		return sendTarget{}, errors.New("--channel and --user are mutually exclusive")
	case channel != "":
		return sendTarget{Channel: channel}, nil
	}
	return sendTarget{Channel: strings.Join(resolvedUsers, ","), Users: resolvedUsers}, nil
}

func resolveUserTargets(profile config.WorkspaceProfile, values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range xstrings.SplitCSV(value) {
			user := strings.TrimSpace(resolveAlias(profile, part))
			if user == "" {
				return nil, errors.New("user alias resolves to an empty target")
			}
			out = append(out, user)
		}
	}
	return out, nil
}

func messageUserTargetScopes(users []string) cliscope.Requirement {
	if len(users) > 1 {
		if messageTargetsNeedEmailLookup(users) {
			return cliscope.AllOf("chat:write", "mpim:write", "users:read.email")
		}
		return cliscope.AllOf("chat:write", "mpim:write")
	}
	if messageTargetsNeedEmailLookup(users) {
		return cliscope.AllOf("chat:write", "im:write", "users:read.email")
	}
	return cliscope.AllOf("chat:write", "im:write")
}

func messageTargetsNeedEmailLookup(users []string) bool {
	for _, user := range users {
		if strings.Contains(user, "@") {
			return true
		}
	}
	return false
}

func resolveMessageUserIDs(ctx context.Context, client *slackgo.Client, users []string) ([]string, error) {
	out := make([]string, 0, len(users))
	for _, user := range users {
		if !strings.Contains(user, "@") {
			out = append(out, user)
			continue
		}
		resolved, err := client.GetUserByEmailContext(ctx, user)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved.ID)
	}
	return out, nil
}

func openMessageUserChannel(ctx context.Context, client *slackgo.Client, teamID string, users []string) (string, error) {
	if err := cliscope.Require(ctx, client, teamID, messageUserTargetScopes(users)); err != nil {
		return "", err
	}
	resolvedUsers, err := resolveMessageUserIDs(ctx, client, users)
	if err != nil {
		return "", err
	}
	opened, _, _, err := client.OpenConversationContext(ctx, &slackgo.OpenConversationParameters{
		Users:    resolvedUsers,
		ReturnIM: true,
	})
	if err != nil {
		return "", err
	}
	return opened.ID, nil
}

// ResolveAlias resolves a channel/user alias from the workspace profile.
func ResolveAlias(profile config.WorkspaceProfile, value string) string {
	return resolveAlias(profile, value)
}

func resolveAlias(profile config.WorkspaceProfile, value string) string {
	if value == "" || profile.Aliases == nil {
		return value
	}
	if resolved, ok := profile.Aliases[value]; ok {
		return resolved
	}
	return value
}

const maxMessageBytes = 4 << 20

// ReadMessageSource reads the message content from the given source.
func ReadMessageSource(stdin io.Reader, src Source) (string, error) {
	sourceCount := 0
	if src.Message != "" {
		sourceCount++
	}
	if src.File != "" {
		sourceCount++
	}
	if sourceCount != 1 {
		return "", errors.New("exactly one message source is required")
	}
	if src.Message != "" {
		return validateMessageSource(src.Message)
	}
	if src.File == "-" {
		if stdin == nil {
			return "", errors.New("stdin is unavailable")
		}
		raw, err := cliutil.ReadInput(stdin, maxMessageBytes, "message from stdin")
		if err != nil {
			return "", err
		}
		return validateMessageSource(string(raw))
	}
	raw, err := cliutil.ReadInputFile(xfilepath.Expand(src.File), maxMessageBytes, "message file")
	if err != nil {
		return "", err
	}
	return validateMessageSource(string(raw))
}

func validateMessageSource(content string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return "", errors.New("message source must not be empty")
	}
	return content, nil
}

// ComposeBlocks converts message content into Slack Block Kit blocks.
func ComposeBlocks(content string, raw bool, attribution agent.Attribution) ([]slackgo.Block, error) {
	if raw {
		if !strings.HasPrefix(strings.TrimSpace(content), "[") {
			return nil, errors.New("blocks must be a JSON array")
		}
		var parsed slackgo.Blocks
		if err := json.Unmarshal([]byte(content), &parsed); err != nil {
			// SDK decode errors can quote unreviewed input fields.
			return nil, errors.New("blocks contain invalid or unsupported Block Kit JSON")
		}
		if attribution.Enabled {
			parsed.BlockSet = append(parsed.BlockSet, blockkit.AttributionBlockWithMessage(attribution.Emoji, attribution.Message))
		}
		if err := blockkit.ValidateBlocks(parsed.BlockSet); err != nil {
			return nil, err
		}
		if parsed.BlockSet == nil {
			parsed.BlockSet = []slackgo.Block{}
		}
		return parsed.BlockSet, nil
	}

	blocks, err := blockkit.FromMarkdown(content)
	if err != nil {
		return nil, err
	}
	if attribution.Enabled {
		blocks = append(blocks, blockkit.AttributionBlockWithMessage(attribution.Emoji, attribution.Message))
	}
	if err := blockkit.ValidateBlocks(blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

// MessageOptions builds the Slack message options for sending or updating.
// Raw Block Kit omits text so its JSON source never becomes notification text.
func MessageOptions(content string, blocks []slackgo.Block, raw bool) []slackgo.MsgOption {
	var options []slackgo.MsgOption
	// An explicit empty array clears blocks without replacing existing text.
	if !raw && (blocks == nil || len(blocks) > 0) {
		options = append(options, slackgo.MsgOptionText(strings.TrimSpace(content), false))
	}
	if blocks != nil {
		options = append(options, slackgo.MsgOptionBlocks(blocks...))
	}
	return options
}

// PermalinkText returns the trailing message-id segment of a Slack
// permalink (e.g. "p1778384683937369") so terminal renderers can show a
// short clickable label rather than the full URL. Falls back to the URL
// itself if parsing fails or the path doesn't have the expected shape.
// Exported so other CLI packages (e.g. file uploads) can reuse the
// short-label rendering for Slack URLs.
func PermalinkText(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Path == "" {
		return rawURL
	}
	base := path.Base(u.Path)
	if base == "." || base == "/" {
		return rawURL
	}
	return base
}

// Permalink fetches the permalink for a message, returning nil on failure.
func Permalink(ctx context.Context, client *slackgo.Client, channel, ts string) *string {
	if channel == "" || ts == "" {
		return nil
	}
	value, err := client.GetPermalinkContext(ctx, &slackgo.PermalinkParameters{Channel: channel, Ts: ts})
	if err != nil || value == "" {
		return nil
	}
	return cliutil.StringPtr(value)
}

func writeRuntimeError(runtime *cliruntime.RootRuntime, err clioutput.CLIError) error {
	return cliruntime.WriteRuntimeError(runtime, err)
}
