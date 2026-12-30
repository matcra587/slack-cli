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

	termansi "github.com/gechr/x/ansi"
	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinaryMessageSendAndReplyOptions(t *testing.T) {
	binary := buildSlackBinary(t)
	const metadata = `{"event_type":"private_event-Review2","event_payload":{"id":9007199254740993,"key":"private_value"}}`
	const parent = "1746284582.000001"
	for _, tc := range []struct {
		name, mode, method, links, media, broadcast string
		args                                        []string
		withMetadata                                bool
		warning                                     string
		exit                                        int
	}{
		{"defaults", "json", "chat.postMessage", "", "", "", nil, false, "", 0},
		{"send", "json", "chat.postMessage", "false", "true", "", []string{"--metadata-file=-", "--unfurl-links=false", "--unfurl-media"}, true, "", 0},
		{"reply", "compact", "chat.postMessage", "true", "false", "true", []string{"--parent=" + parent, "--broadcast", "--unfurl-links", "--unfurl-media=false", "--metadata-file=FILE"}, true, "", 0},
		{"schedule", "human", "chat.scheduleMessage", "", "true", "", []string{"--schedule=1h", "--unfurl-media"}, false, "", 0},
		{"short send", "compact", "chat.postMessage", "true", "false", "", []string{"-M", "-", "-l", "-A=false"}, true, "", 0},
		{"reply short", "human", "chat.postMessage", "false", "true", "true", []string{"--parent=" + parent, "-B", "-l=false", "-A"}, false, "", 0},
		{"reply false", "json", "chat.postMessage", "", "", "", []string{"--parent=" + parent, "--broadcast=false"}, false, "", 0},
		{"schedule short", "json", "chat.scheduleMessage", "false", "false", "", []string{"--schedule=1h", "-l=false", "-A=false"}, false, "", 0},
		{"schedule links", "compact", "chat.scheduleMessage", "true", "", "", []string{"--schedule=1h", "--unfurl-links"}, false, "", 0},
		{"preview send", "human", "", "false", "true", "", []string{"--dry-run", "-M", "-", "-l=false", "-A"}, true, "", 0},
		{"preview styled", "human", "", "false", "true", "", []string{"--dry-run", "-M", "-", "-l=false", "-A", "--color=always"}, true, "", 0},
		{"preview schedule", "json", "", "true", "false", "", []string{"--dry-run", "--schedule=1h", "-l", "-A=false"}, false, "", 0},
		{"preview reply", "json", "", "", "", "false", []string{"--dry-run", "--parent=" + parent, "-B=false"}, false, "", 0},
		{"preview default", "human", "", "", "", "", []string{"--dry-run", "--parent=" + parent}, false, "", 0},
		{"preview default compact", "compact", "", "", "", "", []string{"--dry-run", "--parent=" + parent}, false, "", 0},
		{"preview reply false", "human", "", "", "false", "false", []string{"--dry-run", "--parent=" + parent, "--broadcast=false", "--unfurl-media=false"}, false, "", 0},
		{"bad links", "json", "", "", "", "", []string{"-l=maybe"}, false, "", 4},
		{"bad media", "compact", "", "", "", "", []string{"--unfurl-media=maybe"}, false, "", 4},
		{"bad broadcast", "human", "", "", "", "", []string{"--parent=" + parent, "-B=maybe"}, false, "", 4},
		{"bad reply links", "compact", "", "", "", "", []string{"--parent=" + parent, "--unfurl-links=maybe"}, false, "", 4},
		{"bad reply media", "json", "", "", "", "", []string{"--parent=" + parent, "-A=maybe"}, false, "", 4},
		{"bad reply broadcast", "json", "", "", "", "", []string{"--parent=" + parent, "--broadcast=maybe"}, false, "", 4},
		{"bad send links", "human", "", "", "", "", []string{"--unfurl-links=maybe"}, false, "", 4},
		{"bad send media", "json", "", "", "", "", []string{"-A=maybe"}, false, "", 4},
		{"empty metadata", "json", "", "", "", "", []string{"-M="}, false, "", 4},
		{"missing metadata file", "compact", "", "", "", "", []string{"--metadata-file=missing-synthetic-file"}, false, "", 4},
		{"warning", "human", "chat.postMessage", "", "", "", []string{"--metadata-file=-"}, true, "metadata_ignored", 0},
		{"warning json", "json", "chat.postMessage", "", "", "", []string{"--metadata-file=-"}, true, "metadata_ignored", 0},
		{"schema warning", "human", "chat.postMessage", "", "", "", []string{"--metadata-file=-"}, true, "invalid_metadata_schema", 0},
		{"schema warning json", "json", "chat.postMessage", "", "", "", []string{"--metadata-file=-"}, true, "invalid_metadata_schema", 0},
		{"schema warning reply", "compact", "chat.postMessage", "", "", "", []string{"--parent=" + parent, "--metadata-file=-"}, true, "invalid_metadata_schema", 0},
		{"preview", "compact", "", "false", "", "true", []string{"--parent=" + parent, "--dry-run", "--metadata-file=-", "--unfurl-links=false", "--broadcast"}, true, "", 0},
		{"schedule metadata", "json", "", "", "", "", []string{"--schedule=1h", "--metadata-file=-"}, false, "", 4},
		{"send broadcast", "json", "", "", "", "", []string{"--broadcast"}, false, "", 4},
		{"double stdin", "json", "", "", "", "", []string{"--file=-", "--metadata-file=-"}, false, "", 4},
		{"invalid preview", "human", "", "", "", "", []string{"--dry-run", "--metadata-file=-", "--parent=" + parent}, false, "", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method := strings.TrimPrefix(r.URL.Path, "/api/")
				if tc.method == "" {
					t.Error("invalid input or preview reached Slack")
				}
				if method != "chat.postMessage" && method != "chat.scheduleMessage" {
					writeSlackHTTPRecovery(t, w, r, method)
					return
				}
				writes.Add(1)
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				form := r.PostForm
				wantThread, wantMetadata := "", ""
				if strings.Contains(strings.Join(tc.args, " "), "--parent=") {
					wantThread = parent
				}
				if tc.withMetadata {
					wantMetadata = metadata
				}
				if r.Method != http.MethodPost || method != tc.method || form.Get("channel") != "C123" || form.Get("thread_ts") != wantThread || form.Get("unfurl_links") != tc.links || form.Get("unfurl_media") != tc.media || form.Get("reply_broadcast") != tc.broadcast || form.Get("metadata") != wantMetadata || form.Get("text") != "Review" {
					t.Error("wrong post fields")
				}
				if method == "chat.scheduleMessage" {
					writeSlackHTTPRecovery(t, w, r, method)
					return
				}
				warning := ""
				if tc.warning != "" {
					warning = `,"warning":"` + tc.warning + `","response_metadata":{"warnings":["` + tc.warning + `","private_value"]}`
				}
				writeJSON(w, `{"ok":true,"channel":"C123","ts":"1746284582.123456","message":{"type":"message","ts":"1746284582.123456","text":"Review","metadata":`+metadata+`}`+warning+`}`)
			}))
			defer server.Close()
			args := []string{"message", "send", "--channel=C123", "--no-attribution", "--no-throttle", "--output=" + tc.mode}
			if strings.Contains(strings.Join(tc.args, " "), "--parent=") {
				args = append([]string{"reply"}, args[2:]...)
			}
			if tc.name != "double stdin" {
				args = append(args, "--message=Review")
			}
			stdin := metadata
			if tc.name == "invalid preview" {
				stdin = `{"event_type":"private_event","event_payload":null}`
			}
			for _, arg := range tc.args {
				if arg == "--metadata-file=FILE" {
					path := filepath.Join(t.TempDir(), "metadata.json")
					if err := os.WriteFile(path, []byte(metadata), 0o600); err != nil {
						t.Fatal(err)
					}
					arg = "--metadata-file=" + path
				}
				args = append(args, arg)
			}
			out, stderr, err := runSlackBinary(t, binary, writePipeConfig(t), server.URL, stdin, args...)
			wantWrites := int32(0)
			if tc.method != "" {
				wantWrites = 1
			}
			if exitCode(err) != tc.exit || writes.Load() != wantWrites || strings.Contains(out+stderr, "private_") {
				t.Fatalf("exit=%d writes=%d stdout=%s stderr=%s", exitCode(err), writes.Load(), out, stderr)
			}
			if tc.mode != "human" && (!json.Valid([]byte(out)) || stderr != "") {
				t.Fatal("invalid machine output")
			}
			if tc.warning != "" {
				if strings.Count(out+stderr, tc.warning) != 1 || strings.Contains(out+stderr, "retry") || writes.Load() != 1 || !strings.Contains(out, "1746284582.123456") {
					t.Fatalf("unexpected metadata warning: %s %s", out, stderr)
				}
			}
			if tc.exit != 0 {
				if tc.mode == "human" && (out != "" || stderr == "") || tc.mode != "human" && (!strings.Contains(out, `"data":null`) || !strings.Contains(out, "validation_error")) {
					t.Fatalf("invalid option result: %s %s", out, stderr)
				}
				return
			}
			if tc.method != "" {
				receipt := "1746284582.123456"
				if tc.method == "chat.scheduleMessage" {
					receipt = "Q123"
				}
				if !strings.Contains(out, receipt) || strings.Contains(out, "dry_run=true") || strings.Contains(out, `"dry_run":true`) {
					t.Fatalf("unexpected receipt: %s", out)
				}
				return
			}
			if tc.mode == "human" {
				if tc.name == "preview styled" {
					if !strings.Contains(out, "\x1b[") {
						t.Fatal("missing styled output")
					}
					out = termansi.Strip(out)
				}
				if stderr != "" || !strings.Contains(out, "dry_run=true") || strings.Contains(out, "metadata=true") != tc.withMetadata || strings.Contains(out, "Message sent") {
					t.Fatalf("unexpected preview: %s %s", out, stderr)
				}
				for key, want := range map[string]string{"broadcast": tc.broadcast, "unfurl_links": tc.links, "unfurl_media": tc.media} {
					if strings.Contains(out, key+"=") != (want != "") || want != "" && !strings.Contains(out, key+"="+want) {
						t.Fatalf("wrong human preview for %s: %s", key, out)
					}
				}
				return
			}
			var preview struct {
				DryRun   bool `json:"dry_run"`
				Delivery map[string]bool
			}
			data := []byte(out)
			if tc.mode == "json" {
				var frame struct{ Data json.RawMessage }
				if json.Unmarshal(data, &frame) != nil {
					t.Fatal(out)
				}
				data = frame.Data
			}
			if json.Unmarshal(data, &preview) != nil || !preview.DryRun || preview.Delivery["metadata"] != tc.withMetadata || tc.name == "preview default compact" && preview.Delivery != nil {
				t.Fatal(out)
			}
			for key, want := range map[string]string{"broadcast": tc.broadcast, "unfurl_links": tc.links, "unfurl_media": tc.media} {
				if value, ok := preview.Delivery[key]; ok != (want != "") || ok && (value != (want == "true")) {
					t.Fatalf("wrong preview for %s: %s", key, out)
				}
			}
		})
	}
}

func TestBinaryMessageMetadataRejectsInvalidEventNamesBeforeSlack(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, name := range []string{"release.review", "release review", " review", "review ", "release\treview", "release/review"} {
		t.Run(name, func(t *testing.T) {
			server := testutil.NewSlackServer(t, nil)
			body, err := json.Marshal(map[string]any{"event_type": name, "event_payload": map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			out, stderr, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), string(body), "message", "send", "--channel=C123", "--message=Review", "--metadata-file=-", "--output=json")
			if exitCode(err) != 4 || stderr != "" || !strings.Contains(out, `"type":"validation_error"`) || !strings.Contains(out, "event_type") || strings.Contains(out, name) || len(server.Requests("auth.test")) != 0 || len(server.Requests("chat.postMessage")) != 0 {
				t.Fatalf("invalid event name reached Slack or produced wrong error: %s %s", out, stderr)
			}
		})
	}
}

func TestBinaryMessageMetadataInputLimit(t *testing.T) {
	binary := buildSlackBinary(t)
	const body = `{"event_type":"review","event_payload":{}}`
	for _, size := range []int{4 << 20, 4<<20 + 1} {
		server := testutil.NewSlackServer(t, nil)
		input := body + strings.Repeat(" ", size-len(body))
		out, diag, err := runSlackBinary(t, binary, writePipeConfig(t), server.BaseURL(), input, "message", "send", "--channel=C123", "--message=Review", "-M", "-", "--output=compact", "--dry-run")
		if diag != "" || len(server.Requests("auth.test")) != 0 || len(server.Requests("chat.postMessage")) != 0 {
			t.Fatalf("unexpected metadata preview effects: %s", diag)
		}
		if size == 4<<20 {
			if err != nil || !strings.Contains(out, `"metadata":true`) || !strings.Contains(out, `"dry_run":true`) {
				t.Fatal(out)
			}
		} else if exitCode(err) != 4 || !strings.Contains(out, "validation_error") || !strings.Contains(out, `"data":null`) {
			t.Fatal(out)
		}
	}
}

func TestBinaryMessageMetadataValidation(t *testing.T) {
	binary := buildSlackBinary(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid metadata reached Slack") }))
	defer server.Close()
	for i, body := range []string{`null`, `[]`, `{"event_type":" " ,"event_payload":{}}`, `{"event_type":"private_event"}`, `{"event_payload":{}}`, `{"event_type":"private_event","event_payload":[]}`, `{"event_type":"private_event","event_payload":{},"extra":true}`, `{"event_type":"private_event","event_payload":{}} {}`, `{"event_type":"private_event","event_payload":{},"event_payload":{}}`, `{"event_type":"private_event"`} {
		args := []string{"message", "send", "--user=U123", "--message=Review", "--metadata-file=-", "--output=json"}
		if i%2 == 0 {
			args = []string{"reply", "--parent=1746284582.000001", "--channel=C123", "--message=Review", "--metadata-file=-", "--output=compact", "--dry-run"}
		}
		out, stderr, err := runSlackBinary(t, binary, writePipeConfig(t), server.URL, body, args...)
		if exitCode(err) != 4 || stderr != "" || !strings.Contains(out, `"data":null`) || strings.Contains(out, "private_event") {
			t.Fatalf("case %d: exit=%d stdout=%s stderr=%s", i, exitCode(err), out, stderr)
		}
	}
}
