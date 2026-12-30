//go:build integration

package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"getsteep.dev/steep"
	"getsteep.dev/steep/reel"
	"getsteep.dev/steep/reel/vt"
	"github.com/matcra587/slack-cli/internal/config"
	"github.com/matcra587/slack-cli/internal/testutil"
	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

func terminal(t *testing.T, configPath, baseURL string, args ...string) *steep.Harness {
	t.Helper()
	return terminalCommand(t, configPath, baseURL, append(args, "--color=never")...)
}

func terminalCommand(t *testing.T, configPath, baseURL string, args ...string) *steep.Harness {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), buildSlackBinary(t), args...)
	cmd.Dir = filepath.Dir(configPath)
	cmd.Env = append(isolatedRuntimeEnv(t), "SLICK_CONFIG="+filepath.Base(configPath), "TERM=xterm-256color")
	if baseURL != "" {
		cmd.Env = append(cmd.Env, "SLACK_CLI_BASE_URL="+baseURL, "SLACK_TEST_TOKEN=xoxb-synthetic-watch")
	}
	options := []steep.Option{steep.WithIgnoreEnv(true), steep.WithWindowSize(100, 24), steep.WithTimeout(10 * time.Second)}
	if os.Getenv("SLICK_TEST_RECORD") == "1" {
		options = append(options, steep.WithArtifacts(filepath.Join(repoRoot(t), "bin", "steep")), steep.WithExportAlways(), steep.WithSlow(150*time.Millisecond), steep.WithRecording(reel.Profile{Outputs: reel.MustFiles(t.Name() + ".gif")}))
	}
	return steep.NewExecHarness(t, cmd, options...)
}

func recordingCaption(h *steep.Harness, text string) {
	if os.Getenv("SLICK_TEST_RECORD") == "1" {
		h.Caption(text).Sleep(time.Second)
	}
}

func waitForField(h *steep.Harness, label string) *steep.Harness {
	return h.Wait("┃ " + label)
}

func TestTerminalConfigInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	h := terminal(t, path, "", "config", "init")
	waitForField(h, "> default").Key("ctrl+a").Key("ctrl+k").Type("review").Wait("review").Key("enter")
	waitForField(h, "Default message channel").Type("C123REVIEW").Wait("C123REVIEW").Key("enter")
	waitForField(h, "Add visible attribution to sent messages?").Key("y")
	waitForField(h, "Attribution emoji").Type(":eyes:").Wait(":eyes:").Key("enter")
	waitForField(h, "Attribution message").Type("Review ready").Wait("Review ready").Key("enter")
	if code := h.ExitStatus(); code != 0 {
		t.Fatalf("config init exited %d", code)
	}
	h.Require("Config initialized")
	cfg, err := config.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	profile := cfg.Workspaces["review"]
	if cfg.DefaultWorkspace != "review" || profile.DefaultChannel != "C123REVIEW" || profile.TokenRef != "" {
		t.Fatal("unexpected saved profile")
	}
	a := profile.Attribution
	if a.Enabled == nil || !*a.Enabled || a.Emoji != ":eyes:" || a.Message != "Review ready" {
		t.Fatal("unexpected saved attribution")
	}
	recordingCaption(h, "Profile and attribution verified on disk")
}

func existingTerminalConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := &config.Config{
		SchemaVersion:    config.SchemaVersion,
		DefaultWorkspace: "keep",
		Workspaces:       map[string]config.WorkspaceProfile{"keep": {Name: "keep"}},
	}
	if err := config.SaveFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTerminalConfigInitDeclineKeepsExisting(t *testing.T) {
	path := existingTerminalConfig(t)
	prior, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := terminal(t, path, "", "config", "init", "--profile", "replacement")
	h.Wait("Overwrite existing config?").Wait("Keep existing").Key("n")
	if code := h.ExitStatus(); code != 0 {
		t.Fatalf("decline exited %d", code)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(prior) {
		t.Fatal("decline changed the saved config")
	}
	h.Require("Config unchanged")
	h.RequireNot("Config initialized")
	h.RequireNot("replacement")
}

func TestTerminalConfigInitAcceptsOverwrite(t *testing.T) {
	path := existingTerminalConfig(t)
	h := terminal(t, path, "", "config", "init", "--profile", "replacement")
	h.Wait("Overwrite existing config?").Wait("Keep existing").Key("y")
	if code := h.ExitStatus(); code != 0 {
		t.Fatalf("overwrite exited %d", code)
	}
	h.Require("Config initialized")
	cfg, err := config.LoadFile(path)
	if err != nil || cfg.DefaultWorkspace != "replacement" || len(cfg.Workspaces) != 1 {
		t.Fatal("accepted overwrite did not initialize the requested profile")
	}
	if _, exists := cfg.Workspaces["keep"]; exists {
		t.Fatal("accepted overwrite retained the old profile")
	}
}

func watchTerminal(t *testing.T, reactions testutil.SlackHandler) *steep.Harness {
	t.Helper()
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"reactions.get":      reactions,
		"conversations.info": watchChannel,
	})
	return startWatch(t, server)
}

func watchChannel(testutil.SlackRequest) testutil.SlackResponse {
	return testutil.JSONResponse(slackfixture.Channel)
}

func startWatch(t *testing.T, server *testutil.SlackServer) *steep.Harness {
	t.Helper()
	return terminal(t, writePipeConfig(t), server.BaseURL(), "react", "watch", "--channel=C123", "--timestamp="+listTarget, "--emoji=eyes", "--interval=1s", "--no-throttle", "--timeout=8s")
}

func TestTerminalWatchSeesIndependentReaction(t *testing.T) {
	first := make(chan struct{})
	var added atomic.Bool
	var polls atomic.Int32
	server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
		"conversations.info": watchChannel,
		"reactions.get": func(req testutil.SlackRequest) testutil.SlackResponse {
			if req.Form.Get("channel") != "C123" || req.Form.Get("timestamp") != listTarget {
				t.Error("watch changed its target")
			}
			if polls.Add(1) == 1 {
				close(first)
				return testutil.JSONResponse(slackfixture.ReactionsEmpty)
			}
			if !added.Load() {
				return testutil.JSONResponse(slackfixture.ReactionsEmpty)
			}
			return testutil.JSONResponse(slackfixture.ReactionsEyes)
		},
		"reactions.add": func(req testutil.SlackRequest) testutil.SlackResponse {
			if req.Form.Get("channel") != "C123" || req.Form.Get("timestamp") != listTarget || req.Form.Get("name") != "eyes" || added.Swap(true) {
				t.Error("unexpected reaction target or duplicate mutation")
			}
			return testutil.JSONResponse(`{"ok":true}`)
		},
	})
	h := startWatch(t, server)
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not poll")
	}
	_, diag, err := runSlackBinary(t, buildSlackBinary(t), writePipeConfig(t), server.BaseURL(), "", "react", "add", "--channel=C123", "--timestamp="+listTarget, "--emoji=eyes", "--no-throttle", "--output=json")
	if err != nil || diag != "" || !added.Load() {
		t.Fatal("independent reaction failed")
	}
	checkWatch(t, h, 0, vt.ProgramDone)
	h.Require("eyes")
	if polls.Load() < 2 || len(server.Requests("reactions.add")) != 1 {
		t.Fatal("watch did not observe the independent reaction")
	}
}

func checkWatch(t *testing.T, h *steep.Harness, exit int, state vt.ProgramState) {
	t.Helper()
	if code := h.ExitStatus(); code != exit {
		t.Fatalf("watch exit %d, want %d", code, exit)
	}
	statuses := h.ProgramStatuses()
	if len(statuses) != 1 || statuses[0].State != state || statuses[0].App != "slick" || statuses[0].Title != "react.watch" {
		t.Fatalf("unexpected watch status: %v", statuses)
	}
}

func TestTerminalWatchDone(t *testing.T) {
	h := watchTerminal(t, func(testutil.SlackRequest) testutil.SlackResponse {
		return testutil.JSONResponse(slackfixture.ReactionsEyes)
	})
	checkWatch(t, h, 0, vt.ProgramDone)
	h.Require("eyes")
	recordingCaption(h, "Reaction found · exit 0 · done")
}

func TestTerminalWatchCancel(t *testing.T) {
	requested := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	h := watchTerminal(t, func(testutil.SlackRequest) testutil.SlackResponse {
		select {
		case requested <- struct{}{}:
		default:
		}
		<-release
		return testutil.JSONResponse(slackfixture.ReactionsEmpty)
	})
	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not poll")
	}
	recordingCaption(h, "Waiting for a reaction · press Ctrl+C")
	h.KeyCtrlC()
	checkWatch(t, h, 6, vt.ProgramIdle)
	recordingCaption(h, "Watch canceled · exit 6 · idle")
}

func TestTerminalSearchHighlights(t *testing.T) {
	const query = `in:builds "release notes" review -draft`
	const messages = `"messages":{"matches":[{"ts":"1746284582.123456","text":"","blocks":[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Review release notes for builds"}]}]}]}],"paging":{"page":1,"pages":1}}`
	const files = `,"files":{"matches":[{"id":"F1","name":"review.txt","title":"Release Notes"}],"paging":{"page":1,"pages":1}}`
	for _, tc := range []struct {
		name, method, extra string
		flags               []string
		bold                bool
	}{
		{"default", "search.messages", "", nil, true},
		{"combined", "search.all", files, []string{"--include-files", "--full", "--color=always"}, true},
		{"plain", "search.all", files, []string{"--include-files", "--color=never"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				tc.method: func(testutil.SlackRequest) testutil.SlackResponse {
					return testutil.JSONResponse(`{"ok":true,` + messages + tc.extra + `}`)
				},
			})
			args := []string{"lookup", "messages", "--query", query, "--no-throttle"}
			h := terminalCommand(t, writeStatusUserConfig(t), server.BaseURL(), append(args, tc.flags...)...)
			if code := h.ExitStatus(); code != 0 {
				t.Fatalf("search exited %d: %s", code, h.View())
			}
			requests := server.Requests(tc.method)
			if len(requests) != 1 || requests[0].Form.Get("query") != query || requests[0].Form.Has("highlight") {
				t.Fatalf("unexpected search request: %+v", requests)
			}
			plain := reel.TextStyle{NotAttrs: vt.AttrBold}
			match := plain
			if tc.bold {
				match = reel.TextStyle{Attrs: vt.AttrBold}
			}
			h.Require("Review release notes for builds")
			h.RequireFor(reel.Styled(reel.Contains("Review"), match))
			h.RequireFor(reel.Styled(reel.Contains("release notes"), match))
			h.RequireFor(reel.Styled(reel.Contains("for builds"), plain))
			if tc.extra != "" {
				h.Require("review.txt")
				h.RequireFor(reel.Styled(reel.Contains("review"), match))
				h.RequireFor(reel.Styled(reel.Contains(".txt"), plain))
				h.RequireFor(reel.Styled(reel.Contains("Release Notes"), match))
			}
		})
	}
}
