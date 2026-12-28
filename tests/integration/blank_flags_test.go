//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBinaryExplicitBlanksNeverSelectDefaults(t *testing.T) {
	binary := buildSlackBinary(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	const cfg = `schema_version = "1"
default_workspace = "default"
[workspaces.default]
name = "default"
team_id = "T123"
token_type = "user"
token_ref = "env:SLACK_TEST_TOKEN"
default_channel = "CDEFAULT"
[workspaces.default.aliases]
blank = "   "
`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		writeJSON(w, `{"ok":false,"error":"unexpected_request"}`)
	}))
	defer server.Close()

	t.Run("omitted target and schedule", func(t *testing.T) {
		out, diag, err := runSlackBinary(t, binary, path, server.URL, "", "message", "send", "-m", "review", "--dry-run", "--output=json")
		var frame struct {
			OK   bool
			Data struct {
				DryRun  bool `json:"dry_run"`
				Message struct{ Channel, TS string }
			}
		}
		if err != nil || diag != "" || requests.Load() != 0 || json.Unmarshal([]byte(out), &frame) != nil ||
			!frame.OK || !frame.Data.DryRun || frame.Data.Message.Channel != "CDEFAULT" || frame.Data.Message.TS != "dry-run" {
			t.Fatal("omitting the destination and schedule must still preview an immediate send to the default channel")
		}
	})
	t.Run("explicit emoji clear", func(t *testing.T) {
		out, diag, err := runSlackBinary(t, binary, path, server.URL, "", "bookmark", "edit", "-c", "C1", "--id=B1", "--emoji=", "--dry-run", "--output=json")
		var frame struct {
			OK   bool
			Data struct{ Changes struct{ Emoji *string } }
		}
		if err != nil || diag != "" || requests.Load() != 0 || json.Unmarshal([]byte(out), &frame) != nil ||
			!frame.OK || frame.Data.Changes.Emoji == nil || *frame.Data.Changes.Emoji != "" {
			t.Fatal("an explicit empty bookmark emoji must still preview a clear")
		}
	})
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"user", []string{"message", "send", "-m", "review", "--user="}},
		{"channel", []string{"message", "send", "-m", "review", "-c", " \t"}},
		{"attached user", []string{"message", "send", "-m", "review", "-u="}},
		{"clustered channel", []string{"message", "send", "-m", "review", "-Qc="}},
		{"attached thread", []string{"file", "upload", "-c", "C1", "-f", "-", "-N", "a.txt", "-t="}},
		{"attached watch user", []string{"react", "watch", "-c", "C1", "-t", "1746284582.123456", "-e", "eyes", "-U="}},
		{"attached workspace", []string{"-w=", "workspace", "list"}},
		{"attached API output", []string{"api", "call", "auth.test", "-O="}},
		{"repeated recipient", []string{"message", "send", "-m", "review", "-u", "U1", "-u", ""}},
		{"leading recipient", []string{"message", "send", "-m", "review", "-u", ",U1"}},
		{"missing middle recipient", []string{"message", "send", "-m", "review", "--user=U1, ,U2"}},
		{"scheduled recipient", []string{"message", "send", "-m", "review", "--user=U1,", "-s", "1h"}},
		{"schedule", []string{"message", "send", "-m", "review", "-c", "C1", "--schedule="}},
		{"short schedule", []string{"message", "send", "-m", "review", "-c", "C1", "-s", " \t"}},
		{"workspace", []string{"--workspace=", "message", "send", "-m", "review", "-c", "C1"}},
		{"short workspace", []string{"cache", "clear", "-w", " "}},
		{"upload thread", []string{"file", "upload", "-c", "C1", "-f", "-", "-N", "a.txt", "--thread="}},
		{"short thread", []string{"file", "upload", "-c", "C1", "-f", "-", "-N", "a.txt", "-t", " \t"}},
		{"watch user", []string{"react", "watch", "-c", "C1", "-t", "1746284582.123456", "-e", "eyes", "--user="}},
		{"short watch user", []string{"react", "watch", "-c", "C1", "-t", "1746284582.123456", "-e", "eyes", "-U", " "}},
		{"scheduled channel", []string{"message", "scheduled", "list", "--channel="}},
		{"scheduled list alias", []string{"message", "scheduled", "list", "-c", "blank"}},
		{"scheduled delete alias", []string{"message", "scheduled", "delete", "-c", "blank", "--scheduled-id=Q1"}},
		{"channel lookup", []string{"lookup", "channel", "--channel="}},
		{"user lookup", []string{"lookup", "user", "-u", " "}},
		{"history thread", []string{"history", "list", "-c", "C1", "--thread="}},
		{"history user", []string{"history", "list", "-c", "C1", "-U", " "}},
		{"history start", []string{"history", "list", "-c", "C1", "--since="}},
		{"history end", []string{"history", "list", "-c", "C1", "--until="}},
		{"user filter", []string{"lookup", "user", "--filter="}},
		{"channel filter", []string{"lookup", "channel", "-f", " "}},
		{"reaction batch", []string{"react", "add", "-c", "C1", "-t", "1746284582.123456", "-e", "eyes", "-e", ""}},
		{"empty emoji in batch", []string{"react", "remove", "-c", "C1", "-t", "1746284582.123456", "-e", "eyes, ,rocket"}},
		{"dnd user", []string{"dnd", "info", "--user="}},
		{"dnd users", []string{"dnd", "team", "-U", "U1", "-U", ""}},
		{"api input", []string{"api", "call", "auth.test", "--input="}},
		{"api output", []string{"api", "call", "auth.test", "--output-file="}},
		{"filename", []string{"file", "upload", "-c", "C1", "-f", path, "--filename="}},
		{"message file", []string{"message", "send", "-m", "review", "--file="}},
		{"reply text", []string{"reply", "-c", "C1", "-p", "1746284582.123456", "-f", "-", "--message="}},
		{"completion", []string{"--@complete=", "message", "send", "-m", "review"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"json", "compact", "human"} {
				args := append([]string{"--output=" + mode, "--color=never"}, tc.args...)
				if mode == "compact" {
					args = append(args, "--dry-run")
				}
				before := requests.Load()
				out, diag, err := runSlackBinary(t, binary, path, server.URL, "text", args...)
				if count := requests.Load() - before; exitCode(err) != 4 || count != 0 {
					t.Fatalf("%s: exit %d, requests %d, want validation exit 4 before any requests", mode, exitCode(err), count)
				}
				if mode == "human" {
					if out != "" || strings.TrimSpace(diag) == "" {
						t.Fatal("human validation should only write diagnostics")
					}
					continue
				}
				var frame struct {
					OK   bool
					Meta struct {
						ExitCode int `json:"exit_code"`
					}
					Errors []struct{ Type string }
				}
				if diag != "" || json.Unmarshal([]byte(out), &frame) != nil || frame.OK || frame.Meta.ExitCode != 4 || len(frame.Errors) != 1 || frame.Errors[0].Type != "validation_error" {
					t.Fatalf("%s: missing validation error envelope", mode)
				}
			}
		})
	}
}
