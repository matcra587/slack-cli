package user

import (
	"net/mail"
	"strings"

	"github.com/matcra587/slack-cli/internal/cli/cliutil"
	climessage "github.com/matcra587/slack-cli/internal/cli/message"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	cliscope "github.com/matcra587/slack-cli/internal/cli/scope"
	slackclient "github.com/matcra587/slack-cli/internal/cli/slackclient"
	slackgo "github.com/slack-go/slack"
	"github.com/spf13/cobra"
)

// ListData is the result type for user list operations.
type ListData struct {
	Users      []clioutput.User      `json:"users"`
	Pagination *clioutput.Pagination `json:"pagination,omitempty"`
}

func (d ListData) WithPagination(pagination *clioutput.Pagination) any {
	d.Pagination = pagination
	return d
}

var _ clioutput.PlainRenderer = ListData{}

func (d ListData) WritePlain(c *clioutput.CommandContext, command string, pagination *clioutput.Pagination) error {
	return c.WriteUsers(command, d.Users, pagination)
}

// InfoData is the result type for user info operations.
type InfoData struct {
	User clioutput.User `json:"user"`
}

var _ clioutput.PlainRenderer = InfoData{}

func (d InfoData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	user := d.User
	event := c.ResultEventWithStyles(command, clioutput.EntityFieldStyle("user", user.ID)).
		Str("user", clioutput.TerminalField(user.ID)).
		Str("name", clioutput.TerminalField(user.Name))
	if user.Deleted != nil {
		clioutput.ApplyBoolStateStyle(c.StdoutLogger(), c.Theme, "deleted", *user.Deleted)
	}
	event = clioutput.AddBoolField(event, "deleted", user.Deleted)
	if user.Timezone != nil {
		timezone := clioutput.TerminalField(*user.Timezone)
		if !c.StdoutLogger().Output().ColorsDisabled() {
			clioutput.ApplyPreStyledKey(c.StdoutLogger(), "timezone")
			timezone = clioutput.RenderTimezone(c.Theme, timezone)
		}
		event = event.Str("timezone", timezone)
	}
	if user.Presence != nil {
		event = event.Str("presence", clioutput.TerminalField(*user.Presence))
	}
	if user.StatusText != nil {
		event = event.Str("status_text", clioutput.TerminalField(*user.StatusText))
	}
	if p := user.Profile; p != nil {
		event = event.Str("display_name", clioutput.TerminalField(p.DisplayName)).
			Str("real_name", clioutput.TerminalField(p.RealName)).
			Str("title", clioutput.TerminalField(p.Title)).
			Str("pronouns", clioutput.TerminalField(p.Pronouns)).
			Str("status_emoji", clioutput.TerminalField(p.StatusEmoji)).
			Int("status_expiration", p.StatusExpiration)
	}
	event.Msg(clioutput.ActionLabel(command))
	return nil
}

type listOptions struct {
	MaxItems       int
	Cursor         string
	Filter         string
	Presence       bool
	Profile        bool
	IncludeDeleted bool
}

// NewLookupUserCommand returns the "lookup user" subcommand.
func NewLookupUserCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	opts := listOptions{}
	userCmd := &cobra.Command{
		Use:     "user",
		PreRunE: runtime.RejectBlankFlags("filter", "email"),
		Short:   "Look up Slack users",
		Example: `  # Find a person by email
  $ slick lookup user --email alice@example.com

  # Read the full profile for a user ID
  $ slick lookup user --user U123 --profile`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("user") || cmd.Flags().Changed("email") {
				return runUserInfoValue(cmd, runtime, "lookup.user", opts)
			}
			return runUserListWithCommand(cmd, runtime, "lookup.user", opts)
		},
	}
	userCmd.Flags().StringP("user", "u", "", "Slack user ID or alias")
	userCmd.Flags().StringP("email", "e", "", "Slack user email address (exclusive with --user)")
	userCmd.Flags().BoolVarP(&opts.Profile, "profile", "P", false, "Fetch extended profile fields for --user or --email")
	userCmd.Flags().IntVarP(&opts.MaxItems, "max-items", "M", 0, "Maximum users in one list page (0 uses the default page size)")
	userCmd.Flags().StringVarP(&opts.Cursor, "cursor", "C", "", "List pagination cursor")
	userCmd.Flags().StringVarP(&opts.Filter, "filter", "f", "", "Filter the list by ID or name")
	userCmd.Flags().BoolVarP(&opts.Presence, "presence", "p", false, "Fetch presence for --user or --email")
	userCmd.Flags().BoolVarP(&opts.IncludeDeleted, "include-deleted", "d", false, "Include deleted or deactivated users in the list")
	return userCmd
}

func runUserListWithCommand(cmd *cobra.Command, runtime *cliruntime.RootRuntime, command string, opts listOptions) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	if opts.Profile {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--profile requires --user or --email"))
	}
	if opts.Presence {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--presence requires --user or --email; Slack no longer supports presence in user lists"))
	}
	if opts.MaxItems < 0 {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--max-items must be zero or greater"))
	}
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
	}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("users:read")); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	options := []slackgo.GetUsersOption{}
	if opts.MaxItems > 0 {
		options = append(options, slackgo.GetUsersOptionLimit(opts.MaxItems))
	}
	if opts.Cursor != "" {
		options = append(options, slackgo.GetUsersOptionCursor(opts.Cursor))
	}
	// Slack retired the users.list presence parameter; explicit user lookups
	// still fetch presence through users.getPresence below.
	pager := client.GetUsersPaginated(options...)
	page, err := pager.Next(cmd.Context())
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	users := filterUsers(usersFromSlack(page.Users, opts.IncludeDeleted), opts.Filter)
	return ctx.WriteResultWithPagination(command, ListData{Users: users}, &clioutput.Pagination{
		Cursor:        cliutil.StringPtr(opts.Cursor),
		NextCursor:    cliutil.StringPtr(page.Cursor),
		HasMore:       page.Cursor != "",
		MaxItems:      cliutil.IntPtr(opts.MaxItems),
		ItemsReturned: new(len(users)),
	})
}

func runUserInfoValue(cmd *cobra.Command, runtime *cliruntime.RootRuntime, command string, opts listOptions) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	for _, flag := range []string{"max-items", "cursor", "filter", "include-deleted"} {
		if cmd.Flags().Changed(flag) {
			return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--"+flag+" is only supported when listing users; omit --user and --email"))
		}
	}
	flags := cmd.Flags()
	if flags.Changed("email") && flags.Changed("user") {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--user and --email are mutually exclusive"))
	}
	var userID, email string
	scopes := []string{"users:read"}
	if flags.Changed("email") {
		email, _ = flags.GetString("email")
		email = strings.TrimSpace(email)
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || address.Name != "" {
			return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--email must be a single email address"))
		}
		scopes = []string{"users:read.email"}
		if opts.Presence {
			scopes = append(scopes, "users:read")
		}
	} else {
		userID, _ = flags.GetString("user")
		userID = strings.TrimSpace(climessage.ResolveAlias(profile, strings.TrimSpace(userID)))
		if userID == "" {
			return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("user is required"))
		}
	}
	if opts.Profile {
		scopes = append(scopes, "users.profile:read")
	}
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return clioutput.WriteCommandError(ctx, slackclient.CLIError(cmd.Context(), err))
	}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf(scopes...)); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	var user *slackgo.User
	if email != "" {
		user, err = slackclient.UserByEmail(cmd.Context(), client, email)
	} else {
		user, err = client.GetUserInfoContext(cmd.Context(), userID)
	}
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
	}
	if userID != "" && user.ID != userID {
		return clioutput.WriteCommandError(ctx, clioutput.RuntimeCLIError("Slack returned a different user ID than requested"))
	}
	result := clioutput.UserFromSlack(*user)
	result.Presence = nil
	if opts.Profile {
		p, err := client.GetUserProfileContext(cmd.Context(), &slackgo.GetUserProfileParameters{UserID: user.ID})
		if err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		result.Profile = &clioutput.UserProfile{
			DisplayName: p.DisplayName, RealName: p.RealName, Title: p.Title, Pronouns: p.Pronouns,
			StatusEmoji: p.StatusEmoji, StatusExpiration: p.StatusExpiration,
		}
	}
	if opts.Presence {
		presenceResult, err := client.GetUserPresenceContext(cmd.Context(), user.ID)
		if err != nil {
			return clioutput.WriteCommandError(ctx, clioutput.CliErrorFromSlack(cmd.Context(), err, ""))
		}
		if strings.TrimSpace(presenceResult.Presence) != "" {
			p := presenceResult.Presence
			result.Presence = &p
		}
	}
	return ctx.WriteResult(command, InfoData{User: result})
}

// UsersFromSlack converts a slice of slack-go Users to User DTOs.
func UsersFromSlack(users []slackgo.User, includeDeleted bool) []clioutput.User {
	return usersFromSlack(users, includeDeleted)
}

func usersFromSlack(users []slackgo.User, includeDeleted bool) []clioutput.User {
	out := make([]clioutput.User, 0, len(users))
	for _, user := range users {
		if user.Deleted && !includeDeleted {
			continue
		}
		out = append(out, clioutput.UserFromSlack(user))
	}
	return out
}

func filterUsers(users []clioutput.User, filter string) []clioutput.User {
	if filter == "" {
		return users
	}
	out := make([]clioutput.User, 0, len(users))
	for _, user := range users {
		if cliutil.ContainsAnyFold(filter, user.ID, user.Name) {
			out = append(out, user)
		}
	}
	return out
}
