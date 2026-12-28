package main

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	cliconfig "github.com/matcra587/slack-cli/internal/cli/config"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	cliruntime "github.com/matcra587/slack-cli/internal/cli/runtime"
	"github.com/matcra587/slack-cli/internal/config"
	"github.com/spf13/cobra"
)

func TestCommandTreeHelpColor(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "")
	t.Setenv("NO_COLOR", "")
	cfg := &config.Config{}
	root := NewRootCommand(WithConfig(cfg))
	root.InitDefaultHelpCmd()
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		path := strings.Fields(cmd.CommandPath())[1:]
		t.Run(strings.Join(path, "-"), func(t *testing.T) {
			for _, tc := range []struct {
				mode, color, none string
				tty               bool
			}{
				{"human", "never", "", true},
				{"human", "auto", "", false},
				{"human", "auto", "1", true},
				{"json", "always", "", true},
				{"compact", "always", "", true},
			} {
				t.Setenv("NO_COLOR", tc.none)
				args := append(path, "--color="+tc.color, "--output="+tc.mode, "--help")
				out, errout, err := executeAuthRootWithInput(t, cfg, "", nil, "http://127.0.0.1:1", strings.NewReader(""), tc.tty, args)
				if err != nil || out == "" || strings.Contains(out+errout, "\x1b") {
					t.Fatalf("%s %s NO_COLOR=%q: invalid help, err=%v", tc.mode, tc.color, tc.none, err)
				}
			}
		})
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
}

func TestForcedPipeHelp(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, path := range [][]string{nil, {"manifest", "template"}} {
		args := append(path, "--color=always", "--output=human", "--help")
		out, diag, err := executeAuthRootWithInput(t, &config.Config{}, "", nil, "http://127.0.0.1:1", strings.NewReader(""), false, args)
		if err != nil || diag != "" || !strings.Contains(out, "\x1b[") || len(path) > 0 && !strings.Contains(ansi.Strip(out), "Templates") {
			t.Fatalf("%v: missing forced help styles or sections: err=%v diag=%q color=%t text=%q", path, err, diag, strings.Contains(out, "\x1b["), ansi.Strip(out))
		}
	}
}

func TestColorResultAndDiagnostics(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "")
	for _, tc := range []struct {
		mode, color, none string
		tty, colored      bool
	}{
		{"human", "never", "", true, false},
		{"human", "auto", "", false, false},
		{"human", "auto", "1", true, false},
		{"human", "always", "1", false, true},
		{"json", "always", "", true, false},
		{"compact", "always", "", true, false},
	} {
		t.Setenv("NO_COLOR", tc.none)
		for _, invalid := range []bool{false, true} {
			args := []string{"config", "path", "--color=" + tc.color, "--output=" + tc.mode}
			if invalid {
				args = append(args, "--unknown-option")
			}
			var stdout, stderr strings.Builder
			root, runtime := NewRootCommandWithRuntime(WithConfig(&config.Config{}), WithConfigPath(t.TempDir()+"/prefs.toml"), WithIO(strings.NewReader(""), &stdout, &stderr), WithTTY(tc.tty))
			input := prepareInvocation(root, args)
			root.SetArgs(input.args)
			runtime.OutputMode = input.output
			_, err := executeRoot(context.Background(), root, runtime)
			if err != nil {
				err = cliruntime.WriteRuntimeError(runtime, validationCLIError(err.Error()))
			}
			out, diag := stdout.String(), stderr.String()
			if invalid && (!strings.Contains(out+diag, "unknown-option") || (diag != "") != (tc.mode == "human") || (out != "") != (tc.mode != "human")) {
				t.Fatalf("unexpected diagnostic streams: %q %q", out, diag)
			}
			if (err != nil) != invalid || out+diag == "" || strings.Contains(out+diag, "\x1b") != tc.colored {
				t.Fatalf("%s %s NO_COLOR=%q invalid=%t: err=%v out=%q diag=%q", tc.mode, tc.color, tc.none, invalid, err, out, diag)
			}
		}
	}
}

func TestNoColorStyledResults(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("CLICOLOR_FORCE", "")
	var out strings.Builder
	root, runtime := NewRootCommandWithRuntime(WithConfig(&config.Config{}), WithTTY(true), WithIO(strings.NewReader(""), &out, &strings.Builder{}))
	ctx := cliruntime.LocalContext(root, runtime, "fixture")
	ctx.Mode = RenderModePlain
	if err := ctx.WriteResult("auth.status", authStatusData{Workspaces: []authWorkspaceData{{Workspace: "fixture", Authenticated: true, ValidationState: "valid"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ctx.WriteResult("config.list", cliconfig.ListData{Settings: []cliconfig.Entry{{Key: "fixture_key", Value: "value"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ctx.WriteMessages("history.list", []clioutput.Message{{TS: "1746284582.123456", Text: new("Review")}}, &clioutput.Pagination{HasMore: true}); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); strings.Contains(text, "\x1b") || !strings.Contains(text, "Authenticated") || !strings.Contains(text, "fixture_key") || !strings.Contains(text, "has_more") {
		t.Fatalf("unexpected plain output: %q", text)
	}
}
