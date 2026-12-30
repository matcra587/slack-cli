package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cobracli "github.com/gechr/clib/cli/cobra"
	"github.com/matcra587/slack-cli/internal/config"
	"github.com/matcra587/slack-cli/internal/testutil"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func visitCommands(cmd *cobra.Command, visit func(*cobra.Command)) {
	visit(cmd)
	for _, child := range cmd.Commands() {
		visitCommands(child, visit)
	}
}

func flagSpellings(cmd *cobra.Command, flag *pflag.Flag) []string {
	keys := []string{"--" + flag.Name}
	if flag.Shorthand != "" {
		keys = append(keys, "-"+flag.Shorthand)
	}
	for _, meta := range cobracli.FlagMeta(cmd) {
		if meta.Name == flag.Name {
			for _, alias := range meta.Aliases {
				keys = append(keys, "--"+alias)
			}
		}
	}
	return keys
}

func TestCommandTreeInvalidScalarFlags(t *testing.T) {
	invalid := map[string]string{
		"bool":            "not-a-bool",
		"int":             "9223372036854775808",
		"duration":        "9223372036854775808ns",
		"*clog.ColorMode": "not-a-color",
	}
	visitCommands(NewRootCommand(), func(cmd *cobra.Command) {
		cmd.LocalFlags().VisitAll(func(flag *pflag.Flag) {
			value, ok := invalid[flag.Value.Type()]
			if !ok {
				return
			}
			for _, key := range flagSpellings(cmd, flag) {
				t.Run(strings.ReplaceAll(cmd.CommandPath(), " ", "-")+"/"+key, func(t *testing.T) {
					err := cmd.ParseFlags([]string{key + "=" + value})
					failure, ok := errors.AsType[*pflag.InvalidValueError](err)
					if !ok || failure.GetFlag() != flag {
						t.Fatalf("expected invalid value for %s, got %v", key, err)
					}
				})
			}
		})
	})
}

func TestCommandTreeBlankFlags(t *testing.T) {
	const (
		channel     = "--channel=C1"
		target      = channel + " --timestamp=1746284582.123456"
		attribution = "attribution-emoji attribution-label attribution-message"
	)
	// Give each flag a valid command to modify. New string options need an
	// explicit decision even when the command is hidden from the agent schema.
	policies := map[string]struct{ args, reject, allow string }{
		"":                         {"message send --message=review", "@complete workspace", "@shell output"},
		"agent export":             {"--scope=project --harness=codex", "dir harness scope", "format"},
		"agent guide":              {"send-msg", "", "section"},
		"agent schema":             {"", "", "path"},
		"api call":                 {"auth.test", "field input output-file", ""},
		"auth login":               {"", "method oauth-callback-port oauth-client-id oauth-redirect-url scope scope-preset team-id token-env token-file workspace-name", "team-name"},
		"bookmark add":             {channel + " --title=demo --link=https://example.org", "channel link title", "emoji"},
		"bookmark edit":            {channel + " --id=B1", "channel id link title", "emoji"},
		"bookmark list":            {channel, "channel", ""},
		"bookmark remove":          {channel + " --id=B1", "channel id", ""},
		"config init":              {"--force", "profile", attribution + " default-channel"},
		"dnd info":                 {"", "user", ""},
		"dnd team":                 {"", "users", ""},
		"file upload":              {channel + " --file=- --filename=review.txt", "channel file filename thread", attribution + " message title"},
		"health check":             {"", "", "service"},
		"health current":           {"", "", "service"},
		"health history":           {"", "", "service"},
		"history list":             {channel, "channel since thread until user", "cursor"},
		"lookup channel":           {"", "channel filter types", "cursor"},
		"lookup messages":          {"--query=review", "query sort sort-dir", "cursor"},
		"lookup user":              {"", "email filter user", "cursor"},
		"manifest template":        {"", "bot-scope callback-port name preset redirect-url type user-scope", "background-color description format long-description"},
		"message delete":           {target + " --force", "channel timestamp", ""},
		"message edit":             {target + " --message=review", "channel chart display file message timestamp title", attribution},
		"message scheduled delete": {channel + " --scheduled-id=Q1", "channel scheduled-id", ""},
		"message scheduled list":   {"", "channel since until", "cursor"},
		"message send":             {"--message=review", "channel chart display file message metadata-file schedule user title", attribution + " filename"},
		"pin add":                  {target, "channel timestamp", ""},
		"pin list":                 {channel, "channel", ""},
		"pin remove":               {target, "channel timestamp", ""},
		"react add":                {target + " --emoji=eyes", "channel emoji timestamp", ""},
		"react list":               {target, "channel timestamp", ""},
		"react remove":             {target + " --emoji=eyes", "channel emoji timestamp", ""},
		"react watch":              {target + " --emoji=eyes", "channel emoji timestamp user", ""},
		"reply":                    {channel + " --parent=1746284582.123456 --message=review", "channel chart display file message metadata-file parent title", attribution},
		"status set":               {"--text=away", "until", "emoji text"},
	}

	// These options use the exact empty string to reset a selector.
	emptyOnly := []string{"output", "agent export format", "agent guide section", "agent schema path", "lookup messages cursor"}
	t.Chdir(t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	server := blankFlagServer(t)
	visitCommands(NewRootCommand(), func(cmd *cobra.Command) {
		path := strings.Join(strings.Fields(cmd.CommandPath())[1:], " ")
		policy := policies[path]
		delete(policies, path)
		cmd.LocalFlags().VisitAll(func(flag *pflag.Flag) {
			t.Run(strings.ReplaceAll(cmd.CommandPath(), " ", "-")+"/"+flag.Name, func(t *testing.T) {
				switch flag.Value.Type() {
				case "bool", "duration", "int", "*clog.ColorMode":
					for _, v := range []string{"", " \t "} {
						if flag.Value.Set(v) == nil {
							t.Errorf("%s parser accepted %q", flag.Name, v)
						}
					}
					return
				}
				reject := slices.Contains(strings.Fields(policy.reject), flag.Name)
				if reject == slices.Contains(strings.Fields(policy.allow), flag.Name) {
					t.Fatalf("classify --%s as rejecting or accepting blank values", flag.Name)
				}
				if path == "auth login" {
					// The dedicated login contract tests isolate OAuth and credential access.
					return
				}
				args := blankFlagArgs(path, policy.args, flag.Name)
				reset := slices.Contains(emptyOnly, strings.TrimSpace(path+" "+flag.Name))
				for _, key := range flagSpellings(cmd, flag) {
					for _, v := range []string{"", " \t "} {
						wantError := reject || reset && v != ""
						checkBlankFlag(t, server.BaseURL(), append(args, key+"="+v), wantError)
					}
				}
			})
		})
		for name := range strings.FieldsSeq(policy.reject + " " + policy.allow) {
			if cmd.LocalFlags().Lookup(name) == nil {
				t.Errorf("%s --%s no longer exists", cmd.CommandPath(), name)
			}
		}
	})
	for path := range policies {
		t.Errorf("stale blank flag policy for %s", path)
	}
}

func blankFlagArgs(path, args, name string) []string {
	switch {
	case path == "agent export" && name == "dir":
		args = "--format=agent-skill"
	case path == "bookmark edit" && (name == "id" || name == "channel"):
		args += " --title=demo"
	case path == "message send" && name == "schedule":
		args += " --channel=C1"
	case path == "status set" && name == "text":
		args = "--emoji=eyes"
	case name == "file":
		args = strings.ReplaceAll(args, "--message=review", "")
	}
	return slices.DeleteFunc(strings.Fields(path+" "+args+" --dry-run --no-throttle --output=json"), func(arg string) bool {
		return strings.HasPrefix(arg, "--"+name+"=")
	})
}

func checkBlankFlag(t *testing.T, baseURL string, args []string, reject bool) {
	t.Helper()
	cfg := workspaceConfig(config.TokenTypeUser)
	profile := cfg.Workspaces["default"]
	profile.DefaultChannel = "CDEFAULT"
	cfg.Workspaces["default"] = profile
	root, rt := NewRootCommandWithRuntime(WithConfig(cfg), WithConfigPath(filepath.Join(t.TempDir(), "config.toml")),
		WithIO(strings.NewReader("review"), io.Discard, io.Discard), WithTTY(false),
		WithSlackBaseURL(baseURL), WithSlackStatusBaseURL(baseURL),
		WithTokenResolver(TokenResolverFunc(func(context.Context, config.WorkspaceProfile) (string, error) {
			if reject {
				t.Errorf("%q read credentials before validation", args)
			}
			return "synthetic", nil
		})))
	input := prepareInvocation(root, args)
	root.SetArgs(input.args)
	rt.OutputMode, rt.WorkspaceName = input.output, input.workspace
	_, err := executeRoot(t.Context(), root, rt)
	if rt.CancelTimeout != nil {
		rt.CancelTimeout()
	}
	if classified, ok := errors.AsType[CommandError](err); ok && classified.CLIError.ExitCode != ExitCodeValidation {
		t.Fatalf("%q returned exit %d: %v", args, classified.CLIError.ExitCode, err)
	}
	if (err != nil) != reject {
		t.Fatalf("%q: want validation error=%t, got %v", args, reject, err)
	}
}

func blankFlagServer(t *testing.T) *testutil.SlackServer {
	t.Helper()
	response := func(body string) testutil.SlackHandler {
		return func(testutil.SlackRequest) testutil.SlackResponse { return testutil.JSONResponse(body) }
	}
	return testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"api.test":                    response(`{"ok":true}`),
		"/current":                    response(`{"status":"ok","active_incidents":[]}`),
		"/history":                    response(`[]`),
		"conversations.history":       response(`{"ok":true,"messages":[]}`),
		"conversations.list":          response(`{"ok":true,"channels":[]}`),
		"users.list":                  response(`{"ok":true,"members":[]}`),
		"search.messages":             response(`{"ok":true,"messages":{"matches":[],"pagination":{"page":1,"page_count":1}}}`),
		"chat.scheduledMessages.list": response(`{"ok":true,"scheduled_messages":[]}`),
	})
}
