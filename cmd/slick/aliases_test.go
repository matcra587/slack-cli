package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	cobracli "github.com/gechr/clib/cli/cobra"
	"github.com/gechr/clib/complete"
	"github.com/matcra587/docent"
	clicompletion "github.com/matcra587/slack-cli/internal/cli/completion"
	"github.com/spf13/cobra"
)

func TestCommandAliases(t *testing.T) {
	root := NewRootCommand()
	gen := clicompletion.Generator(root)
	short := map[string]string{"list": "ls", "remove": "rm", "delete": "rm", "unset": "rm"}
	visitCommands(root, func(cmd *cobra.Command) {
		if alias := short[cmd.Name()]; alias != "" && !slices.Contains(cmd.Aliases, alias) {
			t.Errorf("%s missing %s", cmd.CommandPath(), alias)
		}
		for _, alias := range cmd.Aliases {
			path := strings.Fields(cmd.CommandPath())[1:]
			path[len(path)-1] = alias
			completionSub(t, gen.Subs, path...)
			got, rest, err := root.Find(path)
			if err != nil || len(rest) != 0 || got != cmd {
				t.Errorf("%v must resolve and complete as %s", path, cmd.CommandPath())
			}
		}
	})
}

func TestUserAndUntilShortcuts(t *testing.T) {
	want := map[string]string{"user": "u", "users": "u", "until": "U", "user-scope": "s"}
	visitCommands(NewRootCommand(), func(cmd *cobra.Command) {
		for _, flag := range cobracli.FlagMeta(cmd) {
			short, reserved := want[flag.Name]
			if (reserved || flag.Short == "u" || flag.Short == "U") && flag.Short != short {
				t.Errorf("%s --%s has -%s, want shorthand %q", cmd.CommandPath(), flag.Name, flag.Short, short)
			}
		}
	})
}

func TestRetiredShortcutsSuggestCurrentFlags(t *testing.T) {
	for _, tc := range []struct{ command, replacement string }{
		{"react watch -U", "--user (-u)"},
		{"dnd team -U", "--users (-u)"},
		{"message scheduled list -u", "--until (-U)"},
		{"manifest template -U", "--user-scope (-s)"},
	} {
		_, _, err := executeTestRoot(t, nil, "", "", strings.Fields(tc.command+"=synthetic-value"))
		if err == nil || !strings.Contains(err.Error(), tc.replacement) || strings.Contains(err.Error(), "synthetic-value") {
			t.Errorf("%s should suggest %s without printing the value, got %v", tc.command, tc.replacement, err)
		}
	}
}

func TestTimestampAliases(t *testing.T) {
	root := NewRootCommand()
	gen := clicompletion.Generator(root)
	want := map[string][]string{
		"timestamp": {"ts"},
		"thread":    {"thread-ts"},
		"parent":    {"thread", "thread-ts"},
	}
	visitCommands(root, func(cmd *cobra.Command) {
		for _, meta := range cobracli.FlagMeta(cmd) {
			for _, alias := range want[meta.Name] {
				f := cmd.Flags().Lookup(meta.Name)
				if !slices.Contains(meta.Aliases, alias) || cmd.Flags().Lookup(alias) != f || !strings.Contains(f.Usage, "--"+alias) {
					t.Errorf("%s --%s must resolve to --%s and appear in help and metadata", cmd.CommandPath(), alias, meta.Name)
				}
				if !cmd.Hidden && cmd.HasParent() && !cmd.Parent().Hidden {
					sub := completionSub(t, gen.Subs, strings.Fields(cmd.CommandPath())[1:]...)
					assertCompletionSpec(t, sub.Specs, alias, func(s complete.Spec) bool { return s.HasArg && s.ShortFlag == "" })
				}
			}
		}
	})
}

func TestAliasCommandBehavior(t *testing.T) {
	run := func(args string) (string, string, error) {
		return executeTestRoot(t, authTestConfig(), "http://127.0.0.1:1", "", strings.Fields(args+" --output=json"))
	}
	for _, tc := range []struct{ canonical, alias string }{
		{"workspace list", "workspace ls"},
		{"message delete --timestamp 123.456", "message rm --ts=123.456"},
		{"message scheduled delete --scheduled-id Q123", "message scheduled rm --scheduled-id Q123"},
		{"reply --parent 123.456 --message hello", "reply --thread 123.456 --message hello"},
		{"reply -p 123.456 --message hello", "reply --thread-ts=123.456 --message hello"},
	} {
		flags := " --dry-run"
		if tc.alias != "workspace ls" {
			flags += " --channel C123"
		}
		want, diag, err := run(tc.canonical + flags)
		if err != nil || want == "" {
			t.Fatalf("%s: %v %s %s", tc.canonical, err, want, diag)
		}
		got, stderr, err := run(tc.alias + flags)
		if err != nil || stderr != diag || got != want {
			t.Errorf("%s: %v %s %s, want %s", tc.alias, err, got, stderr, want)
		}
	}
	got, _, err := run("message rm --channel C123 --ts 123.456")
	if err == nil || !strings.Contains(got, "--force") {
		t.Errorf("missing deletion guard: %v %s", err, got)
	}
}

func TestAliasSchemaPaths(t *testing.T) {
	for _, tc := range []struct{ path, canonical string }{
		{"message rm", "message delete"},
		{"slick message scheduled rm", "message scheduled delete"},
		{"config ls", "config list"},
		{"manifest generate", "manifest template"},
		{"message rm extra", ""},
		{"message ls", ""},
		{"   ", ""},
	} {
		out, _, err := executeTestRoot(t, nil, "", "", []string{"agent", "schema", "--path", tc.path, "-o", "json"})
		if tc.canonical == "" {
			if err == nil || !strings.Contains(out, "unknown command path") {
				t.Errorf("accepted invalid path %q", tc.path)
			}
			continue
		}
		if err != nil {
			t.Fatalf("schema path %q: %v", tc.path, err)
		}
		var schema docent.Command
		if err := json.Unmarshal(schemaArtifact(t, out), &schema); err != nil || schema.Path != "slick "+tc.canonical {
			t.Errorf("schema path %q resolved to %q, want %q (%v)", tc.path, schema.Path, tc.canonical, err)
		}
	}
}

func TestRootHelpListsGlobalShortcuts(t *testing.T) {
	out, _, err := executeTestRoot(t, nil, "", "", []string{"--help"})
	if err != nil {
		t.Fatal(err)
	}
	root := NewRootCommand()
	for _, f := range cobracli.FlagMeta(root) {
		if f.Hidden || !f.Persistent {
			continue
		}
		if !strings.Contains(out, "-"+f.Short+", --"+f.Name) {
			t.Errorf("missing -%s, --%s in root help", f.Short, f.Name)
		}
	}
}
