// Package completion wires shell completions for the `slick` cobra command
// tree, including dynamic Slack-resource handlers for channels, users, and
// configuration keys.
package completion

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	cobracli "github.com/gechr/clib/cli/cobra"
	"github.com/gechr/clib/complete"
	"github.com/gechr/x/shell"
	"github.com/matcra587/slack-cli/internal/agenthelp"
	"github.com/matcra587/slack-cli/internal/blockkit"
	slackcache "github.com/matcra587/slack-cli/internal/cache"
	clicache "github.com/matcra587/slack-cli/internal/cli/cache"
	cliconfig "github.com/matcra587/slack-cli/internal/cli/config"
	climanifest "github.com/matcra587/slack-cli/internal/cli/manifest"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	slackclient "github.com/matcra587/slack-cli/internal/cli/slackclient"
	clitoken "github.com/matcra587/slack-cli/internal/cli/token"
	"github.com/matcra587/slack-cli/internal/config"
	"github.com/matcra587/slack-cli/internal/credentials"
	"github.com/matcra587/slack-cli/internal/slackcatalog"
	slackgo "github.com/slack-go/slack"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const completionTimeout = 5 * time.Second

// Setup registers the clib completion handler on the root command.
func Setup(root *cobra.Command, runtime *cliruntime.RootRuntime) {
	fallback := root.RunE
	completion := cobracli.NewCompletion(root)
	root.RunE = func(cmd *cobra.Command, args []string) error {
		output := &completionOutput{runtime: runtime}
		flags := root.PersistentFlags()
		// Preserve clib's action order: suggestions, install, uninstall, print.
		install := flags.Lookup(complete.FlagInstallCompletion).Value.String() == "true"
		print := flags.Lookup(complete.FlagPrintCompletion).Value.String() == "true"
		uninstall := flags.Lookup(complete.FlagUninstallCompletion).Value.String() == "true"
		kind := flags.Lookup(complete.FlagComplete).Value.String()
		if kind == "" && (install || uninstall || print) {
			sh := flags.Lookup(complete.FlagShell).Value.String()
			if sh == "" {
				sh = shell.Detect()
			}
			if install {
				return installScript(cmd, runtime, sh)
			}
			if uninstall {
				return uninstallScript(cmd, runtime, sh)
			}
			return printScript(root, runtime, sh)
		}

		var generator *complete.Generator
		if kind == "" {
			generator = Generator(root)
		}
		handled, err := completion.Handle(
			generator,
			handlerForRuntime(cmd.Context(), cmd, runtime, output),
			cobracli.WithArgs(args),
		)
		if output.err != nil {
			return output.err
		}
		if err != nil || handled {
			return err
		}
		if fallback != nil {
			return fallback(cmd, args)
		}
		return cmd.Help()
	}
}

// AddCommand registers the `slick completion` subcommand on the root.
func AddCommand(root *cobra.Command, runtime *cliruntime.RootRuntime) {
	cmd := cobracli.CompletionCommand(root, func() *complete.Generator { return Generator(root) })
	for _, child := range cmd.Commands() {
		child.RunE = func(cmd *cobra.Command, _ []string) error {
			return printScript(root, runtime, cmd.Name())
		}
	}
	root.AddCommand(cmd)
}

// Generator returns a clib completion generator for the supplied root command.
func Generator(root *cobra.Command) *complete.Generator {
	gen := complete.NewGenerator("slick", complete.WithOrder(complete.OrderKeep),
		complete.WithShellGenerator(shell.Fish, generateFish)).
		FromFlags(cobracli.FlagMeta(root))
	gen.Subs = addCompletions(root, cobracli.Subcommands(root))
	return gen
}

// Give each spelling its own completion candidate. clib normally recognizes
// command aliases only after entry, and Nushell needs a signature for each.
func addCompletions(parent *cobra.Command, subs []complete.SubSpec) []complete.SubSpec {
	out := make([]complete.SubSpec, 0, len(subs))
	for _, sub := range subs {
		cmd := directChild(parent, sub.Name)
		for _, meta := range cobracli.FlagMeta(cmd) {
			if len(meta.Aliases) == 0 {
				continue
			}
			idx := slices.IndexFunc(sub.Specs, func(s complete.Spec) bool { return s.LongFlag == meta.Name })
			if idx < 0 {
				continue
			}
			spec := &sub.Specs[idx]
			if sub.Name == "login" && meta.Name == "scope" {
				spec.Values = slackcatalog.ScopeNames()
				spec.Repeatable = true
			}
			for _, alias := range meta.Aliases {
				alt := *spec
				alt.LongFlag, alt.ShortFlag = alias, ""
				sub.Specs = append(sub.Specs, alt)
			}
		}
		sub.Subs = addCompletions(cmd, sub.Subs)
		aliases := sub.Aliases
		sub.Aliases = nil
		out = append(out, sub)
		for _, alias := range aliases {
			alt := sub
			alt.Name, alt.Terse = alias, "Alias for "+sub.Name
			out = append(out, alt)
		}
	}
	return out
}

// HandlerForRuntime returns a dynamic-completion handler bound to the runtime.
func HandlerForRuntime(runtime *cliruntime.RootRuntime) complete.Handler {
	return handlerForRuntime(context.Background(), nil, runtime, &completionOutput{runtime: runtime})
}

func handlerForRuntime(ctx context.Context, cmd *cobra.Command, runtime *cliruntime.RootRuntime, output *completionOutput) complete.Handler {
	cfg := runtime.Config
	if runtime.ConfigLoadError != nil {
		cfg = nil
	}
	return completionHandler(ctx, cmd, func(ctx context.Context, profile string) string {
		return tokenFor(ctx, runtime, cfg, profile)
	}, cfg, runtime, output)
}

func tokenFor(ctx context.Context, runtime *cliruntime.RootRuntime, cfg *config.Config, name string) string {
	if ctx.Err() != nil {
		return ""
	}
	if cfg == nil {
		if token, ok := clitoken.RuntimeEnvToken(""); ok {
			return token
		}
		return ""
	}
	profile, err := cfg.ResolveWorkspace(name)
	if err != nil {
		return ""
	}
	if token, err := credentials.RuntimeEnvToken(cfg, profile.Name); err != nil || token != "" {
		return token
	}
	resolver := runtime.TokenResolver
	if resolver == nil {
		resolver = clitoken.CredentialTokenResolver{
			Config:       cfg,
			Store:        runtime.CredentialStore,
			SlackBaseURL: runtime.SlackBaseURL,
			HTTPClient:   runtime.HTTPClient,
			Now:          runtime.Now,
		}
	}
	token, err := resolver.ResolveToken(ctx, profile)
	if err != nil {
		return ""
	}
	return token
}

// Handler returns a dynamic completion handler that uses the supplied token,
// config, and runtime to resolve channel, user, workspace, and config keys.
func Handler(token string, cfg *config.Config, runtime *cliruntime.RootRuntime) complete.Handler {
	return completionHandler(context.Background(), nil, func(context.Context, string) string { return token }, cfg, runtime, &completionOutput{runtime: runtime})
}

func completionHandler(
	parent context.Context,
	cmd *cobra.Command,
	resolveToken func(context.Context, string) string,
	cfg *config.Config,
	runtime *cliruntime.RootRuntime,
	output *completionOutput,
) complete.Handler {
	return func(shell, kind string, args []string) {
		output.reset()
		requested := ""
		if runtime != nil {
			requested = runtime.WorkspaceName
		}
		profileName, profileOK := profileNameFromConfig(cfg, requested)
		switch kind {
		case "workspace":
			for _, name := range cliconfig.WorkspaceNames(cfg) {
				output.print(shell, name, "")
			}
			return
		case "config_key":
			for _, candidate := range cliconfig.KeyCompletions(cfg) {
				// The description follows the last tab, even if the profile name contains one.
				value, desc, _ := strings.CutLast(candidate, "\t")
				output.print(shell, value, desc)
			}
			return
		case "config_value":
			if len(args) == 0 {
				return
			}
			if strings.HasSuffix(args[0], ".default_channel") {
				profileName, profileOK = profileNameFromKey(cfg, args[0])
				kind = "channel"
			} else {
				for _, value := range cliconfig.ValueCompletions(args[0], cfg) {
					output.print(shell, value, "")
				}
				return
			}
		case "guide_workflow":
			for _, workflow := range agenthelp.WorkflowNames() {
				output.print(shell, workflow, "")
			}
			return
		case "cache_resource":
			for _, resource := range clicache.Resources {
				output.print(shell, resource, "")
			}
			return
		case "channel", "user":
		default:
			return
		}
		if !profileOK {
			return
		}
		var profile config.WorkspaceProfile
		if cfg != nil {
			profile = cfg.Workspaces[profileName]
		}
		profile.Name = profileName
		scope := runtime.CacheScope(profile)
		if kind == "channel" && completeCachedChannels(shell, scope, output.print) {
			return
		}
		if kind == "user" && completeCachedUsers(shell, scope, output.print) {
			return
		}

		ctx, cancel := context.WithTimeout(parent, completionTimeout)
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		token := resolveToken(ctx, profileName)
		if strings.TrimSpace(token) == "" || ctx.Err() != nil {
			return
		}
		client := completionClient(ctx, cmd, token, runtime)
		switch kind {
		case "channel":
			completeSlackChannels(ctx, shell, client, output.print)
		case "user":
			completeSlackUsers(ctx, shell, client, output.print)
		}
	}
}

func profileNameFromConfig(cfg *config.Config, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if cfg == nil {
		return "default", name == ""
	}
	profile, err := cfg.ResolveWorkspaceName(name)
	return profile, err == nil
}

func profileNameFromKey(cfg *config.Config, key string) (string, bool) {
	if cfg == nil || cfg.Validate() != nil {
		return "", false
	}
	name, ok := strings.CutPrefix(key, "workspaces.")
	if !ok {
		return "", false
	}
	name, ok = strings.CutSuffix(name, ".default_channel")
	if !ok {
		return "", false
	}
	_, exists := cfg.Workspaces[name]
	return name, exists
}

func completeSlackChannels(ctx context.Context, shell string, client *slackgo.Client, printCompletion func(string, string, string)) {
	channels, _, err := client.GetConversationsContext(ctx, &slackgo.GetConversationsParameters{
		Types: []string{"public_channel", "private_channel", "im", "mpim"},
		Limit: 100,
	})
	if err != nil {
		return
	}
	for _, channel := range channels {
		printCompletion(shell, channel.ID, channelDescription(channel))
	}
}

func completeSlackUsers(ctx context.Context, shell string, client *slackgo.Client, printCompletion func(string, string, string)) {
	users, err := client.GetUsersContext(ctx, slackgo.GetUsersOptionLimit(100))
	if err != nil {
		return
	}
	for _, user := range users {
		if user.Deleted {
			continue
		}
		printCompletion(shell, user.ID, user.Name)
	}
}

func completeCachedUsers(shell string, profile slackcache.Scope, printCompletion func(string, string, string)) bool {
	users, ok := clicache.LoadCachedUsers(profile)
	if !ok {
		return false
	}
	for _, user := range users {
		if !cachedUserActive(user) {
			continue
		}
		printCompletion(shell, user.ID, user.Name)
	}
	return true
}

func completeCachedChannels(shell string, profile slackcache.Scope, printCompletion func(string, string, string)) bool {
	channels, ok := clicache.LoadCachedChannels(profile)
	if !ok {
		return false
	}
	for _, channel := range channels {
		printCompletion(shell, channel.ID, cachedChannelDescription(channel))
	}
	return true
}

func cachedUserActive(user clioutput.User) bool {
	return user.Deleted == nil || !*user.Deleted
}

func completionClient(ctx context.Context, cmd *cobra.Command, token string, runtime *cliruntime.RootRuntime) *slackgo.Client {
	return slackclient.New(ctx, cmd, runtime, token)
}

// WorkspaceNames returns the sorted workspace profile names for the supplied
// configuration. Exported for use by tests and external callers (e.g. main.go's
// schema documentation).
func WorkspaceNames(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	names := make([]string, 0, len(cfg.Workspaces))
	for name := range cfg.Workspaces {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func channelDescription(channel slackgo.Channel) string {
	if channel.Name != "" {
		return channel.Name
	}
	if channel.User != "" {
		return channel.User
	}
	return ""
}

func cachedChannelDescription(channel clioutput.Channel) string {
	if channel.Name != "" {
		return channel.Name
	}
	if channel.User != nil {
		return *channel.User
	}
	return ""
}

// ExtendSlackMetadata attaches clib completion metadata to the per-command
// flags after all subcommands have been added to the root.
func ExtendSlackMetadata(root *cobra.Command) {
	extendRootFlags(root)
	for _, action := range []string{"add", "remove"} {
		extendTimestampFlag(commandPath(root, "pin", action), "timestamp")
	}
	extendMessageFlags(root)
	extendHistoryFlags(root)
	extendReplyFlags(root)
	extendReactFlags(root)
	extendLookupFlags(root)
	extendFileFlags(root)
	extendHealthFlags(root)
	extendStatusFlags(root)
	extendCacheMetadata(root)
	extendManifestFlags(root)
	extendConfigArgs(root)
	extendAgentArgs(root)
	extendAuthMetadata(root)
}

func extendRootFlags(root *cobra.Command) {
	pf := root.PersistentFlags()
	cobracli.Extend(pf.Lookup("workspace"), cobracli.FlagExtra{Complete: "predictor=workspace", Placeholder: "PROFILE", Terse: "workspace"})
	cobracli.Extend(pf.Lookup("output"), cobracli.FlagExtra{
		Group:       "Output",
		Placeholder: "MODE",
		Enum:        clioutput.ValidOutputModes(),
		EnumTerse: []string{
			"auto-detect (human on TTY, JSON otherwise)",
			"human-readable clog event",
			"JSON envelope (meta + data + errors)",
			"JSON data only (no envelope)",
		},
		EnumDefault: clioutput.OutputAuto,
		Terse:       "output format",
	})
	cobracli.Extend(pf.Lookup("color"), cobracli.FlagExtra{
		Group:       "Output",
		Placeholder: "MODE",
		Enum:        []string{"auto", "always", "never"},
		EnumTerse: []string{
			"color when stdout is a TTY",
			"force color on (ANSI escapes always emitted)",
			"never emit color escapes",
		},
		EnumDefault: "auto",
		Terse:       "color mode",
	})
	cobracli.Extend(pf.Lookup("no-throttle"), cobracli.FlagExtra{Group: "Network", Terse: "disable throttle"})
	cobracli.Extend(pf.Lookup("dry-run"), cobracli.FlagExtra{Group: "Safety", Terse: "dry run"})
}

func extendAttributionFlags(cmd *cobra.Command) {
	if cmd == nil {
		return
	}
	cobracli.Extend(flag(cmd, "attribution"), cobracli.FlagExtra{Group: "Attribution", Terse: "force attribution"})
	cobracli.Extend(flag(cmd, "no-attribution"), cobracli.FlagExtra{Group: "Attribution", Terse: "disable attribution"})
	cobracli.Extend(flag(cmd, "attribution-label"), cobracli.FlagExtra{Group: "Attribution", Placeholder: "LABEL", Terse: "label"})
	cobracli.Extend(flag(cmd, "attribution-emoji"), cobracli.FlagExtra{Group: "Attribution", Placeholder: ":robot_face:", Complete: "values=" + strings.Join(cliconfig.CommonEmojis(), " "), Terse: "emoji"})
	cobracli.Extend(flag(cmd, "attribution-message"), cobracli.FlagExtra{Group: "Attribution", Placeholder: "TEXT", Terse: "message"})
}

func extendMessageFlags(root *cobra.Command) {
	send := commandPath(root, "message", "send")
	extendSlackMessageInputFlags(send)
	extendFileNameHint(send)
	extendSlackMessageInputFlags(commandPath(root, "message", "edit"))

	deleteCmd := commandPath(root, "message", "delete")
	extendSlackTargetFlags(deleteCmd)
	extendTimestampFlag(deleteCmd, "timestamp")
	extendDryRunFlag(deleteCmd)
	extendForceFlag(deleteCmd)

	scheduledList := commandPath(root, "message", "scheduled", "list")
	extendChannelFlag(scheduledList, "channel")
	extendCursorFlag(scheduledList)
	cobracli.Extend(flag(scheduledList, "limit"), cobracli.FlagExtra{Placeholder: "N", Terse: "limit"})

	scheduledDelete := commandPath(root, "message", "scheduled", "delete")
	extendChannelFlag(scheduledDelete, "channel")
	cobracli.Extend(flag(scheduledDelete, "scheduled-id"), cobracli.FlagExtra{Placeholder: "QID", Terse: "scheduled id"})
}

func extendHistoryFlags(root *cobra.Command) {
	cmd := commandPath(root, "history", "list")
	extendChannelFlag(cmd, "channel")
	extendUserFlag(cmd, "user")
	extendTimestampFlag(cmd, "since")
	extendTimestampFlag(cmd, "until")
	extendTimestampFlag(cmd, "thread")
	extendMaxItemsFlag(cmd)
	extendCursorFlag(cmd)
	cobracli.Extend(flag(cmd, "reply-limit"), cobracli.FlagExtra{Placeholder: "N", Terse: "reply limit"})
}

func extendReplyFlags(root *cobra.Command) {
	extendSlackMessageInputFlags(commandPath(root, "reply"))
}

func extendReactFlags(root *cobra.Command) {
	extendTimestampFlag(commandPath(root, "react", "watch"), "timestamp")
	for _, action := range []string{"add", "remove"} {
		cmd := commandPath(root, "react", action)
		extendChannelFlag(cmd, "channel")
		extendTimestampFlag(cmd, "timestamp")
		extendEmojiFlag(cmd)
		extendDryRunFlag(cmd)
	}
	list := commandPath(root, "react", "list")
	extendChannelFlag(list, "channel")
	extendTimestampFlag(list, "timestamp")
}

func extendLookupFlags(root *cobra.Command) {
	channel := commandPath(root, "lookup", "channel")
	extendChannelFlag(channel, "channel")
	extendMaxItemsFlag(channel)
	extendCursorFlag(channel)
	cobracli.Extend(flag(channel, "filter"), cobracli.FlagExtra{Placeholder: "TEXT", Terse: "filter"})
	cobracli.Extend(flag(channel, "types"), cobracli.FlagExtra{
		Complete:    "values=public_channel private_channel im mpim dm all,comma",
		Enum:        []string{"public_channel", "private_channel", "im", "mpim", "dm", "all"},
		EnumDefault: "public_channel,private_channel",
		Placeholder: "TYPE",
		Terse:       "conversation types",
	})

	user := commandPath(root, "lookup", "user")
	extendUserFlag(user, "user")
	extendMaxItemsFlag(user)
	extendCursorFlag(user)
	cobracli.Extend(flag(user, "filter"), cobracli.FlagExtra{Placeholder: "TEXT", Terse: "filter"})
	cobracli.Extend(flag(user, "include-deleted"), cobracli.FlagExtra{Terse: "include deleted users"})

	messages := commandPath(root, "lookup", "messages")
	cobracli.Extend(flag(messages, "query"), cobracli.FlagExtra{Placeholder: "QUERY", Terse: "search query"})
	cobracli.Extend(flag(messages, "sort"), cobracli.FlagExtra{
		Enum:        []string{"score", "timestamp"},
		EnumDefault: "score",
		Placeholder: "SORT",
		Terse:       "sort matches",
	})
	cobracli.Extend(flag(messages, "sort-dir"), cobracli.FlagExtra{
		Enum:        []string{"asc", "desc"},
		EnumDefault: "desc",
		Placeholder: "DIRECTION",
		Terse:       "sort direction",
	})
	extendMaxItemsFlag(messages)
	extendCursorFlag(messages)
}

func extendFileFlags(root *cobra.Command) {
	cmd := commandPath(root, "file", "upload")
	extendChannelFlag(cmd, "channel")
	extendFileHint(cmd, "file")
	extendFileNameHint(cmd)
	cobracli.Extend(flag(cmd, "title"), cobracli.FlagExtra{Placeholder: "TITLE", Terse: "file title"})
	cobracli.Extend(flag(cmd, "message"), cobracli.FlagExtra{Placeholder: "TEXT", Terse: "message"})
	extendTimestampFlag(cmd, "thread")
	extendDryRunFlag(cmd)
	extendAttributionFlags(cmd)
}

func extendStatusFlags(root *cobra.Command) {
	set := commandPath(root, "status", "set")
	cobracli.Extend(flag(set, "text"), cobracli.FlagExtra{Placeholder: "TEXT", Terse: "status text"})
	extendEmojiFlag(set)
	cobracli.Extend(flag(set, "expires-in"), cobracli.FlagExtra{Placeholder: "DURATION", Terse: "expires in"})
	cobracli.Extend(flag(set, "until"), cobracli.FlagExtra{Placeholder: "TIME", Terse: "until"})
	extendDryRunFlag(set)

	clear := commandPath(root, "status", "clear")
	extendDryRunFlag(clear)
}

func extendHealthFlags(root *cobra.Command) {
	for _, path := range [][]string{{"health", "current"}, {"health", "check"}} {
		cmd := commandPath(root, path...)
		extendHealthServiceFlag(cmd)
	}
	history := commandPath(root, "health", "history")
	extendHealthServiceFlag(history)
	cobracli.Extend(flag(history, "limit"), cobracli.FlagExtra{Placeholder: "N", Terse: "limit"})
}

func extendHealthServiceFlag(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "service"), cobracli.FlagExtra{
		Enum:        slackStatusServices(),
		EnumTerse:   slackStatusServiceDescriptions(),
		Placeholder: "SERVICE",
		Terse:       "service",
	})
}

func slackStatusServices() []string {
	return []string{
		"Apps/Integrations/APIs",
		"Canvases",
		"Connectivity",
		"Files",
		"Huddles",
		"Login/SSO",
		"Messaging",
		"Notifications",
		"Search",
		"Workflows",
		"Workspace/Org Administration",
	}
}

func slackStatusServiceDescriptions() []string {
	return []string{
		"apps, integrations, and APIs",
		"canvases",
		"connectivity",
		"files",
		"huddles",
		"login and SSO",
		"messaging",
		"notifications",
		"search",
		"workflows",
		"workspace and org administration",
	}
}

func extendPresetFlag(cmd *cobra.Command, name string) {
	names := climanifest.PresetNames()
	for _, preset := range names {
		names = append(names, "-"+preset)
	}
	cobracli.Extend(flag(cmd, name), cobracli.FlagExtra{
		Complete:    "values=" + strings.Join(names, " ") + ",comma",
		Placeholder: "preset",
		Terse:       "scope presets",
	})
}

func extendManifestFlags(root *cobra.Command) {
	cmd := commandPath(root, "manifest", "template")
	cobracli.Extend(flag(cmd, "name"), cobracli.FlagExtra{Placeholder: "name", Terse: "app name"})
	cobracli.Extend(flag(cmd, "description"), cobracli.FlagExtra{Placeholder: "text", Terse: "description"})
	cobracli.Extend(flag(cmd, "long-description"), cobracli.FlagExtra{Placeholder: "text", Terse: "long description"})
	extendPresetFlag(cmd, "preset")
	cobracli.Extend(flag(cmd, "type"), cobracli.FlagExtra{
		Enum:        []string{"user", "bot", "both"},
		EnumDefault: "user",
		Placeholder: "type",
		Terse:       "auth type",
	})
	cobracli.Extend(flag(cmd, "format"), cobracli.FlagExtra{
		Enum:        []string{"json", "yaml"},
		EnumDefault: "json",
		Placeholder: "format",
		Terse:       "format",
	})
	cobracli.Extend(flag(cmd, "redirect-url"), cobracli.FlagExtra{Hint: complete.HintURL, Placeholder: "url", Terse: "redirect URL"})
	cobracli.Extend(flag(cmd, "callback-port"), cobracli.FlagExtra{Placeholder: "port", Terse: "callback port"})
	cobracli.Extend(flag(cmd, "background-color"), cobracli.FlagExtra{Placeholder: "#RRGGBB", Terse: "background"})
}

func extendConfigArgs(root *cobra.Command) {
	for _, path := range [][]string{{"config", "get"}, {"config", "unset"}} {
		if cmd := commandPath(root, path...); cmd != nil {
			cmd.Annotations = mergeClibAnnotation(cmd.Annotations, "dynamic-args='config_key'")
		}
	}
	if cmd := commandPath(root, "config", "set"); cmd != nil {
		cmd.Annotations = mergeClibAnnotation(cmd.Annotations, "dynamic-args='config_key, config_value'")
	}
}

func extendAgentArgs(root *cobra.Command) {
	if cmd := commandPath(root, "agent", "guide"); cmd != nil {
		cmd.Annotations = mergeClibAnnotation(cmd.Annotations, "dynamic-args='guide_workflow'")
	}
}

func extendCacheMetadata(root *cobra.Command) {
	for _, path := range [][]string{{"cache", "users"}, {"cache", "channels"}} {
		cmd := commandPath(root, path...)
		cobracli.Extend(flag(cmd, "refresh"), cobracli.FlagExtra{Terse: "refresh"})
		cobracli.Extend(flag(cmd, "ttl-minutes"), cobracli.FlagExtra{Placeholder: "MINUTES", Terse: "TTL"})
		cobracli.Extend(flag(cmd, "page-size"), cobracli.FlagExtra{Placeholder: "N", Terse: "page size"})
		cobracli.Extend(flag(cmd, "max-pages"), cobracli.FlagExtra{Placeholder: "N", Terse: "max pages"})
	}
	if cmd := commandPath(root, "cache", "clear"); cmd != nil {
		cmd.Annotations = mergeClibAnnotation(cmd.Annotations, "dynamic-args='cache_resource'")
	}
}

func extendAuthMetadata(root *cobra.Command) {
	login := commandPath(root, "auth", "login")
	cobracli.Extend(flag(login, "workspace-name"), cobracli.FlagExtra{Complete: "predictor=workspace", Placeholder: "PROFILE", Terse: "profile"})
	cobracli.Extend(flag(login, "token-file"), cobracli.FlagExtra{Hint: complete.HintFile, Placeholder: "FILE", Terse: "token file"})
	cobracli.Extend(flag(login, "token-env"), cobracli.FlagExtra{Placeholder: "VAR", Terse: "token env"})
	cobracli.Extend(flag(login, "team-id"), cobracli.FlagExtra{Placeholder: "T1234567890", Terse: "workspace ID"})
	cobracli.Extend(flag(login, "team-name"), cobracli.FlagExtra{Placeholder: "NAME", Terse: "workspace name"})
	methodExtra := cobracli.FlagExtra{Enum: []string{"oauth", "token"}, EnumDefault: "token", Placeholder: "METHOD", Terse: "auth method"}
	cobracli.Extend(flag(login, "method"), methodExtra)
	cobracli.Extend(flag(login, "oauth-client-id"), cobracli.FlagExtra{Placeholder: "CLIENT_ID", Terse: "client ID"})
	cobracli.Extend(flag(login, "oauth-redirect-url"), cobracli.FlagExtra{Hint: complete.HintURL, Placeholder: "URL", Terse: "redirect URL"})
	cobracli.Extend(flag(login, "oauth-callback-port"), cobracli.FlagExtra{Placeholder: "PORT", Terse: "callback port"})
	extendPresetFlag(login, "scope-preset")
	cobracli.Extend(flag(login, "scope"), cobracli.FlagExtra{
		Aliases:     []string{"scopes"},
		Complete:    "comma",
		Placeholder: "scope",
		Terse:       "OAuth user scopes",
	})
	extendForceFlag(login)

	for _, path := range [][]string{{"auth", "switch"}, {"auth", "logout"}} {
		if cmd := commandPath(root, path...); cmd != nil {
			cmd.Annotations = mergeClibAnnotation(cmd.Annotations, "dynamic-args='workspace'")
		}
	}
}

func extendSlackTargetFlags(cmd *cobra.Command) {
	extendChannelFlag(cmd, "channel")
	extendUserFlag(cmd, "user")
}

func extendSlackMessageInputFlags(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "channel"), cobracli.FlagExtra{Group: "Message", Complete: "predictor=channel", Placeholder: "CHANNEL", Terse: "channel"})
	cobracli.Extend(flag(cmd, "user"), cobracli.FlagExtra{Group: "Message", Complete: "predictor=user", Placeholder: "USER", Terse: "user"})
	for _, name := range []string{"timestamp", "parent"} {
		extendTimestampFlag(cmd, name)
	}
	cobracli.Extend(flag(cmd, "message"), cobracli.FlagExtra{Group: "Message", Placeholder: "TEXT", Terse: "message"})
	cobracli.Extend(flag(cmd, "file"), cobracli.FlagExtra{Group: "Message", Hint: complete.HintFile, Placeholder: "FILE", Terse: "file"})

	cobracli.Extend(flag(cmd, "blocks"), cobracli.FlagExtra{Group: "Format", Terse: "raw blocks"})
	displays := blockkit.DisplayTypes()
	cobracli.Extend(flag(cmd, "display"), cobracli.FlagExtra{Group: "Format", Complete: "values=" + strings.Join(displays, " "), Enum: displays, Placeholder: "TYPE", Terse: "display type"})
	kinds := blockkit.ChartTypes()
	cobracli.Extend(flag(cmd, "chart"), cobracli.FlagExtra{Group: "Format", Complete: "values=" + strings.Join(kinds, " "), Enum: kinds, Placeholder: "TYPE", Terse: "chart type"})
	cobracli.Extend(flag(cmd, "table"), cobracli.FlagExtra{Group: "Format", Terse: "sortable table"})
	cobracli.Extend(flag(cmd, "card"), cobracli.FlagExtra{Group: "Format", Terse: "display card"})
	cobracli.Extend(flag(cmd, "title"), cobracli.FlagExtra{Group: "Format", Placeholder: "TITLE", Terse: "display title"})
	cobracli.Extend(flag(cmd, "page-size"), cobracli.FlagExtra{Group: "Format", Placeholder: "N", Terse: "table rows per page"})

	cobracli.Extend(flag(cmd, "schedule"), cobracli.FlagExtra{Group: "Delivery", Placeholder: "WHEN", Terse: "schedule"})
	cobracli.Extend(flag(cmd, "metadata-file"), cobracli.FlagExtra{Group: "Delivery", Hint: complete.HintFile, Placeholder: "FILE", Terse: "event metadata"})
	for _, name := range []string{"unfurl-links", "unfurl-media", "broadcast"} {
		cobracli.Extend(flag(cmd, name), cobracli.FlagExtra{Group: "Delivery"})
	}
	extendDryRunFlag(cmd)
	extendAttributionFlags(cmd)
}

func extendChannelFlag(cmd *cobra.Command, name string) {
	cobracli.Extend(flag(cmd, name), cobracli.FlagExtra{Complete: "predictor=channel", Placeholder: "CHANNEL", Terse: "channel"})
}

func extendUserFlag(cmd *cobra.Command, name string) {
	cobracli.Extend(flag(cmd, name), cobracli.FlagExtra{Complete: "predictor=user", Placeholder: "USER", Terse: "user"})
}

func extendTimestampFlag(cmd *cobra.Command, name string) {
	f := flag(cmd, name)
	if f == nil {
		return
	}
	extra := cobracli.FlagExtra{Placeholder: "TS", Terse: name}
	if cmd.Name() == "reply" || cmd.Name() == "edit" {
		extra.Group = "Message"
	}
	switch name {
	case "timestamp":
		extra.Aliases = []string{"ts"}
	case "thread":
		extra.Aliases = []string{"thread-ts"}
	case "parent":
		extra.Aliases = []string{"thread", "thread-ts"}
	}
	if len(extra.Aliases) > 0 {
		f.Usage += " (also --" + strings.Join(extra.Aliases, ", --") + ")"
		normalize := cmd.Flags().GetNormalizeFunc()
		cmd.Flags().SetNormalizeFunc(func(fs *pflag.FlagSet, arg string) pflag.NormalizedName {
			if slices.Contains(extra.Aliases, arg) {
				return pflag.NormalizedName(name)
			}
			return normalize(fs, arg)
		})
	}
	cobracli.Extend(f, extra)
}

func extendFileHint(cmd *cobra.Command, name string) {
	cobracli.Extend(flag(cmd, name), cobracli.FlagExtra{Hint: complete.HintFile, Placeholder: "FILE", Terse: "file"})
}

func extendFileNameHint(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "filename"), cobracli.FlagExtra{Placeholder: "NAME", Terse: "filename"})
}

func extendDryRunFlag(cmd *cobra.Command) {
	if f := flag(cmd, "dry-run"); f != nil {
		cobracli.Extend(f, cobracli.FlagExtra{Group: "Safety", Terse: "dry run"})
	}
}

func extendForceFlag(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "force"), cobracli.FlagExtra{Group: "Safety", Terse: "force"})
}

func extendMaxItemsFlag(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "max-items"), cobracli.FlagExtra{Placeholder: "N", Terse: "max items"})
}

func extendCursorFlag(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "cursor"), cobracli.FlagExtra{Placeholder: "CURSOR", Terse: "cursor"})
}

func extendEmojiFlag(cmd *cobra.Command) {
	cobracli.Extend(flag(cmd, "emoji"), cobracli.FlagExtra{
		Complete:    "values=" + strings.Join(cliconfig.CommonEmojis(), " "),
		Placeholder: ":thumbsup:",
		Terse:       "emoji",
	})
}

func commandPath(root *cobra.Command, path ...string) *cobra.Command {
	current := root
	for _, name := range path {
		current = directChild(current, name)
		if current == nil {
			return nil
		}
	}
	return current
}

func directChild(cmd *cobra.Command, name string) *cobra.Command {
	if cmd == nil {
		return nil
	}
	for _, child := range cmd.Commands() {
		if child.Name() == name {
			return child
		}
	}
	return nil
}

func flag(cmd *cobra.Command, name string) *pflag.Flag {
	if cmd == nil {
		return nil
	}
	return cmd.Flags().Lookup(name)
}

func mergeClibAnnotation(annotations map[string]string, value string) map[string]string {
	if annotations == nil {
		annotations = map[string]string{}
	}
	if existing := strings.TrimSpace(annotations["clib"]); existing != "" {
		annotations["clib"] = existing + "," + value
	} else {
		annotations["clib"] = value
	}
	return annotations
}
