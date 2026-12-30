package main

import (
	"bufio"
	"slices"
	"strings"
	"testing"

	"github.com/gechr/clib/complete"
	clicompletion "github.com/matcra587/slack-cli/internal/cli/completion"
	climanifest "github.com/matcra587/slack-cli/internal/cli/manifest"
	"github.com/matcra587/slack-cli/internal/slackcatalog"
	"github.com/spf13/cobra"
)

func TestRootUsesClibCompletionCommand(t *testing.T) {
	root := NewRootCommand()

	completion := findDirectChild(root, "completion")
	if completion == nil {
		t.Fatal("root command missing clib completion command")
	}
	if !completion.Hidden {
		t.Fatal("completion command should be hidden like pagerduty-client")
	}
	if !root.CompletionOptions.DisableDefaultCmd {
		t.Fatal("cobra default completion command should be disabled")
	}

	stdout, stderr, err := executeTestRoot(t, nil, "https://example.invalid", "", []string{"completion", "fish"})
	if err != nil {
		t.Fatalf("completion fish returned error: %v\nstderr=%s", err, stderr)
	}
	for _, fragment := range []string{
		"slick",
		"--@complete=channel",
		"--@complete=user",
		"--@complete=workspace",
	} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("completion script missing %q:\n%s", fragment, stdout)
		}
	}
	for _, hidden := range []string{
		`complete -c slick -n '__slick_needs_command' -a file `,
	} {
		if strings.Contains(stdout, hidden) {
			t.Fatalf("completion script exposes hidden command candidate %q:\n%s", hidden, stdout)
		}
	}
	if !strings.Contains(stdout, `-a messages -d "Search Slack messages and files"`) {
		t.Fatalf("completion script does not expose public lookup messages command:\n%s", stdout)
	}
}

func TestCompletionGeneratorSearchOrder(t *testing.T) {
	gen := clicompletion.Generator(NewRootCommand())
	messages := completionSub(t, gen.Subs, "lookup", "messages")
	assertCompletionSpec(t, messages.Specs, "sort", func(spec complete.Spec) bool {
		return spec.HasArg && spec.ShortFlag == "s" && slices.Equal(spec.Values, []string{"score", "timestamp"})
	})
	assertCompletionSpec(t, messages.Specs, "sort-dir", func(spec complete.Spec) bool {
		return spec.HasArg && spec.ShortFlag == "d" && slices.Equal(spec.Values, []string{"asc", "desc"})
	})
}

func TestCompletionGeneratorAnnotatesCommonSlackFlags(t *testing.T) {
	gen := clicompletion.Generator(NewRootCommand())

	messageSend := completionSub(t, gen.Subs, "message", "send")
	assertCompletionSpec(t, messageSend.Specs, "channel", func(spec complete.Spec) bool {
		return spec.Dynamic == "channel"
	})
	assertCompletionSpec(t, messageSend.Specs, "user", func(spec complete.Spec) bool {
		return spec.Dynamic == "user"
	})
	assertCompletionSpec(t, messageSend.Specs, "file", func(spec complete.Spec) bool {
		return spec.ValueHint == complete.HintFile
	})
	assertCompletionSpec(t, messageSend.Specs, "schedule", func(spec complete.Spec) bool {
		return spec.HasArg && spec.ShortFlag == "s" && spec.Terse == "schedule"
	})

	scheduledList := completionSub(t, gen.Subs, "message", "scheduled", "list")
	assertCompletionSpec(t, scheduledList.Specs, "channel", func(spec complete.Spec) bool {
		return spec.Dynamic == "channel"
	})
	assertCompletionSpec(t, scheduledList.Specs, "cursor", func(spec complete.Spec) bool {
		return spec.HasArg && spec.ShortFlag == "C" && spec.Terse == "cursor"
	})
	assertCompletionSpec(t, scheduledList.Specs, "limit", func(spec complete.Spec) bool {
		return spec.HasArg && spec.ShortFlag == "L" && spec.Terse == "limit"
	})

	scheduledDelete := completionSub(t, gen.Subs, "message", "scheduled", "delete")
	assertCompletionSpec(t, scheduledDelete.Specs, "channel", func(spec complete.Spec) bool {
		return spec.Dynamic == "channel"
	})
	assertCompletionSpec(t, scheduledDelete.Specs, "scheduled-id", func(spec complete.Spec) bool {
		return spec.HasArg && spec.Terse == "scheduled id"
	})

	historyList := completionSub(t, gen.Subs, "history", "list")
	assertCompletionSpec(t, historyList.Specs, "channel", func(spec complete.Spec) bool {
		return spec.Dynamic == "channel"
	})
	assertCompletionSpec(t, historyList.Specs, "user", func(spec complete.Spec) bool {
		return spec.Dynamic == "user"
	})

	reactAdd := completionSub(t, gen.Subs, "react", "add")
	assertCompletionSpec(t, reactAdd.Specs, "emoji", func(spec complete.Spec) bool {
		return slices.Contains(spec.Values, "thumbsup")
	})

	authLogin := completionSub(t, gen.Subs, "auth", "login")
	assertCompletionSpec(t, authLogin.Specs, "method", func(spec complete.Spec) bool {
		return slices.Contains(spec.Values, "oauth") && slices.Contains(spec.Values, "token")
	})
	assertCompletionSpec(t, authLogin.Specs, "token-file", func(spec complete.Spec) bool {
		return spec.ValueHint == complete.HintFile
	})

	manifestTemplate := completionSub(t, gen.Subs, "manifest", "template")
	assertCompletionSpec(t, manifestTemplate.Specs, "type", func(spec complete.Spec) bool {
		return slices.Contains(spec.Values, "user") && slices.Contains(spec.Values, "bot") && slices.Contains(spec.Values, "both")
	})
	assertCompletionSpec(t, manifestTemplate.Specs, "format", func(spec complete.Spec) bool {
		return slices.Contains(spec.Values, "json") && slices.Contains(spec.Values, "yaml")
	})

	lookupChannel := completionSub(t, gen.Subs, "lookup", "channel")
	assertCompletionSpec(t, lookupChannel.Specs, "types", func(spec complete.Spec) bool {
		return spec.CommaList && slices.Contains(spec.Values, "public_channel") && slices.Contains(spec.Values, "dm")
	})

	healthCheck := completionSub(t, gen.Subs, "health", "check")
	assertCompletionSpec(t, healthCheck.Specs, "service", func(spec complete.Spec) bool {
		return completionSpecContainsValueDesc(spec, "Huddles") &&
			completionSpecContainsValueDesc(spec, "Messaging") &&
			completionSpecContainsValueDesc(spec, "Workspace/Org Administration")
	})
	healthCurrent := completionSub(t, gen.Subs, "health", "current")
	assertCompletionSpec(t, healthCurrent.Specs, "service", func(spec complete.Spec) bool { return completionSpecContainsValueDesc(spec, "Huddles") })
	healthHistory := completionSub(t, gen.Subs, "health", "history")
	assertCompletionSpec(t, healthHistory.Specs, "service", func(spec complete.Spec) bool {
		return completionSpecContainsValueDesc(spec, "Apps/Integrations/APIs") && completionSpecContainsValueDesc(spec, "Huddles")
	})

	configSet := completionSub(t, gen.Subs, "config", "set")
	if got := configSet.DynamicArgs; !slices.Equal(got, []string{"config_key", "config_value"}) {
		t.Fatalf("config set dynamic args = %#v, want config_key/config_value", got)
	}

	cacheClear := completionSub(t, gen.Subs, "cache", "clear")
	if got := cacheClear.DynamicArgs; !slices.Equal(got, []string{"cache_resource"}) {
		t.Fatalf("cache clear dynamic args = %#v, want cache_resource", got)
	}
}

func TestMessageShortcutCompletions(t *testing.T) {
	gen := clicompletion.Generator(NewRootCommand())
	for _, path := range []string{"message send", "message edit", "reply"} {
		t.Run(path, func(t *testing.T) {
			cmd := completionSub(t, gen.Subs, strings.Fields(path)...)
			assertCompletionSpec(t, cmd.Specs, "display", func(spec complete.Spec) bool {
				return spec.ShortFlag == "G" && spec.HasArg && !spec.CommaList && slices.Equal(spec.Values, []string{"container", "layout", "carousel", "task", "plan"})
			})
			assertCompletionSpec(t, cmd.Specs, "chart", func(spec complete.Spec) bool {
				return spec.HasArg && !spec.CommaList && slices.Equal(spec.Values, []string{"pie", "bar", "line", "area"})
			})
			for _, name := range []string{"card", "table", "title", "page-size"} {
				assertCompletionSpec(t, cmd.Specs, name, func(spec complete.Spec) bool {
					return spec.HasArg == (name == "title" || name == "page-size")
				})
			}
			assertCompletionSpec(t, cmd.Specs, "file", func(spec complete.Spec) bool {
				return spec.ValueHint == complete.HintFile
			})
		})
	}
}

func TestOAuthCompletionMatchesOfflineScopesAndPresets(t *testing.T) {
	gen := clicompletion.Generator(NewRootCommand())
	login := completionSub(t, gen.Subs, "auth", "login")
	template := completionSub(t, gen.Subs, "manifest", "template")
	names := slackcatalog.ScopeNames()
	for _, name := range []string{"scope", "scopes"} {
		assertCompletionSpec(t, login.Specs, name, func(spec complete.Spec) bool {
			return spec.CommaList && spec.Repeatable && spec.Dynamic == "" && slices.Equal(spec.Values, names)
		})
	}
	presets := climanifest.PresetNames()
	checkPresets := func(spec complete.Spec) bool {
		for _, name := range presets {
			if !slices.Contains(spec.Values, name) || !slices.Contains(spec.Values, "-"+name) {
				return false
			}
		}
		return spec.CommaList
	}
	assertCompletionSpec(t, login.Specs, "scope-preset", checkPresets)
	assertCompletionSpec(t, template.Specs, "preset", checkPresets)
	for _, preset := range presets {
		scopes, err := climanifest.PresetScopes(preset)
		if err != nil {
			t.Fatal(err)
		}
		for _, scope := range scopes {
			if !slices.Contains(names, scope) {
				t.Errorf("preset %s includes %q, missing from offline completion", preset, scope)
			}
		}
	}
}

func TestCompletionGeneratorLimitsScheduledSubcommands(t *testing.T) {
	gen := clicompletion.Generator(NewRootCommand())
	scheduled := completionSub(t, gen.Subs, "message", "scheduled")

	var got []string
	for _, sub := range scheduled.Subs {
		got = append(got, sub.Name)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"delete", "list", "ls", "rm"}) {
		t.Fatalf("message scheduled completion subcommands = %#v, want delete/list and their aliases", got)
	}
}

func TestCompletionDoesNotUseCobraNativeCompletionHooks(t *testing.T) {
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		t.Helper()
		if cmd.ValidArgsFunction != nil {
			t.Fatalf("%s uses Cobra ValidArgsFunction; completions must be clib metadata/handler only", cmd.CommandPath())
		}
		for _, child := range cmd.Commands() {
			walk(child)
		}
	}
	walk(NewRootCommand())
}

func TestRootCompletionPassesPositionalArgsToClibHandler(t *testing.T) {
	got := captureRootStdout(t, []string{
		"--@complete=config_value",
		"--",
		"workspaces.default.attribution.enabled",
	})
	if !slices.Contains(got, "true") || !slices.Contains(got, "false") {
		t.Fatalf("root completion output = %#v, want boolean value completions", got)
	}
}

func completionSub(t *testing.T, subs []complete.SubSpec, path ...string) complete.SubSpec {
	t.Helper()
	if len(path) == 0 {
		t.Fatal("completionSub requires a path")
	}
	for _, sub := range subs {
		if sub.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return sub
		}
		return completionSub(t, sub.Subs, path[1:]...)
	}
	t.Fatalf("completion subcommand %q not found in %#v", strings.Join(path, " "), subs)
	return complete.SubSpec{}
}

func assertCompletionSpec(t *testing.T, specs []complete.Spec, name string, ok func(complete.Spec) bool) {
	t.Helper()
	for _, spec := range specs {
		if spec.LongFlag == name {
			if !ok(spec) {
				t.Fatalf("completion spec for --%s = %#v", name, spec)
			}
			return
		}
	}
	t.Fatalf("completion spec for --%s not found in %#v", name, specs)
}

func completionSpecContainsValueDesc(spec complete.Spec, value string) bool {
	return slices.ContainsFunc(spec.ValueDescs, func(candidate complete.ValueDesc) bool {
		return candidate.Value == value
	})
}

func captureRootStdout(t *testing.T, args []string) []string {
	t.Helper()
	stdout := &strings.Builder{}
	stderr := &strings.Builder{}
	cmd := NewRootCommand(WithIO(strings.NewReader(""), stdout, stderr), WithTTY(false))
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err != nil {
		t.Fatalf("root completion returned error: %v\nstderr=%s", err, stderr.String())
	}

	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(stdout.String()))
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan root completions: %v", err)
	}
	return lines
}
