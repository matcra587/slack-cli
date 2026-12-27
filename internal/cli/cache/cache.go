// Package cache implements the `slick cache` cobra command tree, which primes,
// prints, and clears the local Slack metadata caches.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gechr/clog"
	slackcache "github.com/matcra587/slack-cli/internal/cache"
	clichannel "github.com/matcra587/slack-cli/internal/cli/channel"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	cliscope "github.com/matcra587/slack-cli/internal/cli/scope"
	slackclient "github.com/matcra587/slack-cli/internal/cli/slackclient"
	"github.com/matcra587/slack-cli/internal/cli/slackmeta"
	cliuser "github.com/matcra587/slack-cli/internal/cli/user"
	"github.com/matcra587/slack-cli/internal/config"
	slackgo "github.com/slack-go/slack"
	"github.com/spf13/cobra"
)

const (
	// metadataTTLMinutes is the freshness window for cached Slack metadata.
	metadataTTLMinutes = 24 * 60
	defaultPageSize    = 200
	defaultMaxPages    = 20
	maxTTLMinutes      = int((1<<63 - 1) / time.Minute)
)

// Resources lists the cacheable resource names.
var Resources = []string{"users", "channels"}

// usersPayload is the on-disk payload for the cached active-user list.
type usersPayload struct {
	Users     []clioutput.User `json:"users"`
	Truncated bool             `json:"truncated,omitempty"`
}

// channelsPayload is the on-disk payload for the cached conversation list.
type channelsPayload struct {
	Channels  []clioutput.Channel `json:"channels"`
	Truncated bool                `json:"truncated,omitempty"`
}

// LoadCachedUsers returns the cached user list for the profile, or
// (nil, false) if the cache is missing, stale, or fails to decode.
func LoadCachedUsers(profile slackcache.Scope) ([]clioutput.User, bool) {
	return slackmeta.LoadCachedUsers(profile)
}

// LoadCachedChannels returns the cached channel list for the profile, or
// (nil, false) if the cache is missing, stale, or fails to decode.
func LoadCachedChannels(profile slackcache.Scope) ([]clioutput.Channel, bool) {
	return slackmeta.LoadCachedChannels(profile)
}

// UsersData is the result returned by `slick cache users`.
type UsersData struct {
	Profile   string           `json:"profile"`
	Users     []clioutput.User `json:"users"`
	Count     int              `json:"count"`
	FromCache bool             `json:"from_cache"`
	FetchedAt time.Time        `json:"fetched_at"`
	Truncated bool             `json:"truncated,omitempty"`
}

// ChannelsData is the result returned by `slick cache channels`.
type ChannelsData struct {
	Profile   string              `json:"profile"`
	Channels  []clioutput.Channel `json:"channels"`
	Count     int                 `json:"count"`
	FromCache bool                `json:"from_cache"`
	FetchedAt time.Time           `json:"fetched_at"`
	Truncated bool                `json:"truncated,omitempty"`
}

// ClearResourceData is the result of `slick cache clear <resource>` —
// a single named resource clear. Cleared=true means the file existed
// and was removed; Cleared=false means the cache was already empty.
// The action label can't distinguish those two outcomes alone, which
// is why the Cleared bool stays.
type ClearResourceData struct {
	Profile  string `json:"profile"`
	Resource string `json:"resource"`
	Cleared  bool   `json:"cleared"`
}

// ClearProfileData is the result of `slick cache clear` (no resource
// argument) — a profile sweep. Resources lists everything removed; an
// empty or nil slice means there was nothing to remove.
type ClearProfileData struct {
	Profile   string   `json:"profile"`
	Resources []string `json:"resources,omitempty"`
}

// PreviewData describes a cache operation without fetching, writing or deleting.
type PreviewData struct {
	Profile  string `json:"profile"`
	Resource string `json:"resource"`
	DryRun   bool   `json:"dry_run"`
}

var _ clioutput.PlainRenderer = PreviewData{}

func (d PreviewData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	c.ResultEvent(command).
		Str("profile", clioutput.TerminalField(d.Profile)).
		Str("resource", clioutput.TerminalField(d.Resource)).
		Bool("dry_run", d.DryRun).
		Msg("Cache preview")
	return nil
}

var _ clioutput.PlainRenderer = UsersData{}

func (d UsersData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	writeCacheSummary(c, command, d.Profile, "users", d.Count, d.FromCache, d.Truncated, d.FetchedAt)
	return nil
}

var (
	_ clioutput.PlainRenderer  = ChannelsData{}
	_ clioutput.ResultEnricher = ChannelsData{}
)

func (d ChannelsData) EnrichResult(c *clioutput.CommandContext) any {
	for i := range d.Channels {
		c.EnrichChannelConversation(&d.Channels[i])
	}
	return d
}

func (d ChannelsData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	writeCacheSummary(c, command, d.Profile, "channels", d.Count, d.FromCache, d.Truncated, d.FetchedAt)
	return nil
}

func writeCacheSummary(c *clioutput.CommandContext, command, profile, resource string, count int, fromCache, truncated bool, fetchedAt time.Time) {
	logger := c.StdoutLogger()
	clioutput.ApplyFieldStyles(logger, c.Theme,
		clioutput.HashedFieldStyle("profile", "workspace:"+profile),
	)
	if truncated {
		clioutput.ApplyBoolStateStyle(logger, c.Theme, "truncated", true)
	}
	event := c.ResultEvent(command).
		Str("profile", clioutput.TerminalField(profile)).
		Str("resource", clioutput.TerminalField(resource))
	// Only show fetched_at when serving from cache; for a fresh fetch
	// from_cache=false already says "just now".
	if fromCache && !fetchedAt.IsZero() {
		event = event.Time("fetched_at", fetchedAt)
	}
	event = event.
		Bool("from_cache", fromCache).
		When(truncated, func(e *clog.Event) { e.Bool("truncated", true) }).
		Int("count", count)
	event.Msg(clioutput.ActionLabel(command))
}

var _ clioutput.PlainRenderer = ClearResourceData{}

func (d ClearResourceData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	logger := c.StdoutLogger()
	clioutput.ApplyFieldStyles(logger, c.Theme,
		clioutput.HashedFieldStyle("profile", "workspace:"+d.Profile),
	)
	event := c.ResultEvent(command).
		Str("profile", clioutput.TerminalField(d.Profile)).
		Str("resource", clioutput.TerminalField(d.Resource)).
		Bool("cleared", d.Cleared)
	if d.Cleared {
		event.Msg(clioutput.ActionLabel(command))
		return nil
	}
	event.Msg("Cache already empty")
	return nil
}

var _ clioutput.PlainRenderer = ClearProfileData{}

func (d ClearProfileData) WritePlain(c *clioutput.CommandContext, command string, _ *clioutput.Pagination) error {
	logger := c.StdoutLogger()
	clioutput.ApplyFieldStyles(logger, c.Theme,
		clioutput.HashedFieldStyle("profile", "workspace:"+d.Profile),
	)
	if len(d.Resources) == 0 {
		c.ResultEvent(command).Str("profile", clioutput.TerminalField(d.Profile)).Msg("Cache already empty")
		return nil
	}
	c.ResultEvent(command).
		Str("profile", clioutput.TerminalField(d.Profile)).
		Str("resources", clioutput.TerminalField(strings.Join(d.Resources, ","))).
		Int("removed_count", len(d.Resources)).
		Msg(clioutput.ActionLabel(command))
	return nil
}

// Options collects the cache CLI flags.
type Options struct {
	Refresh    bool
	TTLMinutes int
	PageSize   int
	MaxPages   int
}

// TTL returns the configured freshness window as a duration.
func (o Options) TTL() time.Duration {
	if o.TTLMinutes <= 0 {
		return 0
	}
	return time.Duration(o.TTLMinutes) * time.Minute
}

// NewCommand returns the `slick cache` parent command.
func NewCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Prime and inspect local Slack metadata caches",
	}
	cmd.AddCommand(newUsersCommand(runtime))
	cmd.AddCommand(newChannelsCommand(runtime))
	cmd.AddCommand(newClearCommand(runtime))
	return cmd
}

func newUsersCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	opts := defaultOptions()
	cmd := &cobra.Command{
		Use:          "users",
		Short:        "Cache and print active Slack users",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUsers(cmd, runtime, opts)
		},
	}
	addFlags(cmd, &opts)
	return cmd
}

func newChannelsCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	opts := defaultOptions()
	cmd := &cobra.Command{
		Use:          "channels",
		Short:        "Cache and print active Slack conversations",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runChannels(cmd, runtime, opts)
		},
	}
	addFlags(cmd, &opts)
	return cmd
}

func newClearCommand(runtime *cliruntime.RootRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:          "clear [resource]",
		Short:        "Clear local Slack metadata caches",
		Args:         cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
		ValidArgs:    Resources,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runClear(cmd, runtime, args)
		},
	}
	return cmd
}

func defaultOptions() Options {
	return Options{
		TTLMinutes: metadataTTLMinutes,
		PageSize:   defaultPageSize,
		MaxPages:   defaultMaxPages,
	}
}

func addFlags(cmd *cobra.Command, opts *Options) {
	cmd.Flags().BoolVarP(&opts.Refresh, "refresh", "r", false, "Force a fetch even when the cache is fresh")
	cmd.Flags().IntVarP(&opts.TTLMinutes, "ttl-minutes", "T", metadataTTLMinutes, "Freshness in minutes (maximum 153722867; nonpositive uses 1440)")
	cmd.Flags().IntVarP(&opts.PageSize, "page-size", "s", defaultPageSize, "Slack page size while priming (maximum 200; nonpositive uses 200)")
	cmd.Flags().IntVarP(&opts.MaxPages, "max-pages", "N", defaultMaxPages, "Maximum Slack pages to fetch (nonpositive uses 20)")
}

func runUsers(cmd *cobra.Command, runtime *cliruntime.RootRuntime, opts Options) (resultErr error) {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	if opts.TTLMinutes > maxTTLMinutes {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--ttl-minutes must not exceed 153722867"))
	}
	if cliruntime.DryRun(cmd) {
		return ctx.WriteResult("cache.users", PreviewData{Profile: profile.Name, Resource: "users", DryRun: true})
	}
	started := false
	defer func() {
		if started {
			ctx.FinishProgramStatus(resultErr)
		}
	}()
	data, fromCache, fetchedAt, err := readOrFetch(runtime.CacheScope(profile), "users", opts.TTL(), opts.Refresh, func() (json.RawMessage, error) {
		started = true
		ctx.ReportProgramStatus(clog.ProgramStateWorking, "", "Fetching user metadata")
		data, err := fetchUsers(cmd, runtime, profile, opts, func(page int) {
			ctx.ReportProgramStatus(clog.ProgramStateWorking, "", fmt.Sprintf("Fetching users page %d", page))
		})
		if err == nil {
			ctx.ReportProgramStatus(clog.ProgramStateWorking, "", "Saving metadata cache")
		}
		return data, err
	})
	if err != nil {
		return clioutput.WriteCommandError(ctx, cliErrorFromCacheError(cmd.Context(), err))
	}
	var payload usersPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.RuntimeCLIError(fmt.Sprintf("cache.users: decode cached payload: %v", err)))
	}
	return ctx.WriteResult("cache.users", UsersData{
		Profile:   profile.Name,
		Users:     payload.Users,
		Count:     len(payload.Users),
		FromCache: fromCache,
		FetchedAt: fetchedAt.UTC(),
		Truncated: payload.Truncated,
	})
}

func runChannels(cmd *cobra.Command, runtime *cliruntime.RootRuntime, opts Options) (resultErr error) {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	if opts.TTLMinutes > maxTTLMinutes {
		return clioutput.WriteCommandError(ctx, clioutput.ValidationCLIError("--ttl-minutes must not exceed 153722867"))
	}
	if cliruntime.DryRun(cmd) {
		return ctx.WriteResult("cache.channels", PreviewData{Profile: profile.Name, Resource: "channels", DryRun: true})
	}
	started := false
	defer func() {
		if started {
			ctx.FinishProgramStatus(resultErr)
		}
	}()
	data, fromCache, fetchedAt, err := readOrFetch(runtime.CacheScope(profile), "channels", opts.TTL(), opts.Refresh, func() (json.RawMessage, error) {
		started = true
		ctx.ReportProgramStatus(clog.ProgramStateWorking, "", "Fetching channel metadata")
		data, err := fetchChannels(cmd, runtime, profile, opts, func(page int) {
			ctx.ReportProgramStatus(clog.ProgramStateWorking, "", fmt.Sprintf("Fetching channels page %d", page))
		})
		if err == nil {
			ctx.ReportProgramStatus(clog.ProgramStateWorking, "", "Saving metadata cache")
		}
		return data, err
	})
	if err != nil {
		return clioutput.WriteCommandError(ctx, cliErrorFromCacheError(cmd.Context(), err))
	}
	var payload channelsPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.RuntimeCLIError(fmt.Sprintf("cache.channels: decode cached payload: %v", err)))
	}
	return ctx.WriteResult("cache.channels", ChannelsData{
		Profile:   profile.Name,
		Channels:  payload.Channels,
		Count:     len(payload.Channels),
		FromCache: fromCache,
		FetchedAt: fetchedAt.UTC(),
		Truncated: payload.Truncated,
	})
}

func runClear(cmd *cobra.Command, runtime *cliruntime.RootRuntime, args []string) error {
	ctx, profile, _, err := cliruntime.CommandContext(cmd, runtime)
	if err != nil {
		return cliruntime.WriteRuntimeError(runtime, clioutput.ValidationCLIError(err.Error()))
	}
	if cliruntime.DryRun(cmd) {
		resource := "all"
		if len(args) != 0 {
			resource = args[0]
		}
		return ctx.WriteResult("cache.clear", PreviewData{Profile: profile.Name, Resource: resource, DryRun: true})
	}
	if len(args) == 0 {
		resources, err := slackcache.ClearProfile(profile.Name)
		if err != nil {
			cliErr := clioutput.RuntimeCLIError(err.Error())
			if len(resources) > 0 {
				cliErr = cliErr.WithDetails(map[string]any{
					"partial":       resources,
					"removed_count": len(resources),
				})
			}
			return clioutput.WriteCommandError(ctx, cliErr)
		}
		return ctx.WriteResult("cache.clear", ClearProfileData{Profile: profile.Name, Resources: resources})
	}
	resource := args[0]
	cleared, err := slackcache.Clear(profile.Name, resource)
	if err != nil {
		return clioutput.WriteCommandError(ctx, clioutput.RuntimeCLIError(err.Error()))
	}
	return ctx.WriteResult("cache.clear", ClearResourceData{Profile: profile.Name, Resource: resource, Cleared: cleared})
}

func readOrFetch(profile slackcache.Scope, resource string, ttl time.Duration, refresh bool, fetch func() (json.RawMessage, error)) (json.RawMessage, bool, time.Time, error) {
	if !refresh {
		if entry, ok, stale, err := profile.Read(resource, ttl); err == nil && ok && !stale && validCachedPayload(resource, entry.Data) {
			return entry.Data, true, entry.FetchedAt, nil
		}
	}
	data, err := fetch()
	if err != nil {
		return nil, false, time.Time{}, err
	}
	entry, err := profile.Write(resource, data)
	if err != nil {
		return nil, false, time.Time{}, err
	}
	return entry.Data, false, entry.FetchedAt, nil
}

func validCachedPayload(resource string, data json.RawMessage) bool {
	var target any
	switch resource {
	case "users":
		target = &usersPayload{}
	case "channels":
		target = &channelsPayload{}
	default:
		return false
	}
	return json.Unmarshal(data, target) == nil
}

func fetchUsers(cmd *cobra.Command, runtime *cliruntime.RootRuntime, profile config.WorkspaceProfile, opts Options, report func(int)) (json.RawMessage, error) {
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return nil, fetchError{err: slackclient.CLIError(cmd.Context(), err)}
	}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, cliscope.AllOf("users:read")); err != nil {
		return nil, fetchError{err: clioutput.CliErrorFromSlack(cmd.Context(), err, "")}
	}
	users, truncated, err := drainUsers(cmd.Context(), client, opts, report)
	if err != nil {
		return nil, err
	}
	return marshalPayload(usersPayload{Users: users, Truncated: truncated})
}

func fetchChannels(cmd *cobra.Command, runtime *cliruntime.RootRuntime, profile config.WorkspaceProfile, opts Options, report func(int)) (json.RawMessage, error) {
	client, err := slackclient.Client(cmd, profile, runtime)
	if err != nil {
		return nil, fetchError{err: slackclient.CLIError(cmd.Context(), err)}
	}
	types := []string{"public_channel", "private_channel", "im", "mpim"}
	if err := cliscope.Require(cmd.Context(), client, profile.TeamID, clichannel.ConversationReadScopeRequirement(types)); err != nil {
		return nil, fetchError{err: clioutput.CliErrorFromSlack(cmd.Context(), err, "")}
	}
	channels, truncated, err := drainChannels(cmd.Context(), client, opts, types, report)
	if err != nil {
		return nil, err
	}
	return marshalPayload(channelsPayload{Channels: channels, Truncated: truncated})
}

func drainUsers(ctx context.Context, client *slackgo.Client, opts Options, report func(int)) ([]clioutput.User, bool, error) {
	pager := client.GetUsersPaginated(slackgo.GetUsersOptionLimit(normalizePageSize(opts.PageSize)))
	users := []clioutput.User{}
	for pageIndex := range normalizeMaxPages(opts.MaxPages) {
		report(pageIndex + 1)
		page, err := pager.Next(ctx)
		if pager.Done(err) {
			return users, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		users = append(users, cliuser.UsersFromSlack(page.Users, false)...)
		if page.Cursor == "" {
			return users, false, nil
		}
		pager = page
	}
	return users, true, nil
}

func drainChannels(ctx context.Context, client *slackgo.Client, opts Options, types []string, report func(int)) ([]clioutput.Channel, bool, error) {
	channels := []clioutput.Channel{}
	cursor := ""
	for pageIndex := range normalizeMaxPages(opts.MaxPages) {
		report(pageIndex + 1)
		page, nextCursor, err := client.GetConversationsContext(ctx, &slackgo.GetConversationsParameters{
			Types:           types,
			Limit:           normalizePageSize(opts.PageSize),
			Cursor:          cursor,
			ExcludeArchived: true,
		})
		if err != nil {
			return nil, false, err
		}
		channels = append(channels, clichannel.ChannelsFromSlack(page)...)
		if nextCursor == "" {
			return channels, false, nil
		}
		cursor = nextCursor
	}
	return channels, true, nil
}

func marshalPayload(value any) (json.RawMessage, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(body), nil
}

func normalizePageSize(value int) int {
	if value <= 0 {
		return defaultPageSize
	}
	if value > 200 {
		return 200
	}
	return value
}

func normalizeMaxPages(value int) int {
	if value <= 0 {
		return defaultMaxPages
	}
	return value
}

type fetchError struct {
	err clioutput.CLIError
}

func (e fetchError) Error() string {
	return e.err.Message
}

func cliErrorFromCacheError(ctx context.Context, err error) clioutput.CLIError {
	if fetchErr, ok := errors.AsType[fetchError](err); ok {
		return fetchErr.err
	}
	return clioutput.CliErrorFromSlack(ctx, err, "")
}
