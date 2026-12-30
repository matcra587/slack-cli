//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBinaryHistoryOptions(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct {
		name, mode, inclusive, metadata string
		args                            []string
		calls, exit                     int32
	}{
		{"default", "json", "0", "0", nil, 1, 0},
		{"channel and replies", "json", "1", "1", []string{"--since=10.000001", "--until=30.000001", "--inclusive", "--include-metadata", "--include-replies", "--reply-limit=1"}, 2, 0},
		{"thread", "compact", "1", "1", []string{"--thread=10.000001", "--since=10.000001", "--inclusive", "--include-metadata"}, 1, 0},
		{"human", "human", "0", "1", []string{"--include-metadata"}, 1, 0},
		{"short flags", "human", "1", "1", []string{"-s", "10.000001", "-i", "-m"}, 1, 0},
		{"false flags", "compact", "0", "0", []string{"-i=false", "-m=false"}, 1, 0},
		{"inclusive only", "json", "1", "0", []string{"-U", "30.000001", "--inclusive"}, 1, 0},
		{"metadata only", "compact", "0", "1", []string{"-m"}, 1, 0},
		{"cursor", "json", "1", "1", []string{"-s", "10.000001", "-i", "-m", "-C", "opaque+/="}, 1, 0},
		{"timestamp as user", "human", "", "", []string{"-u", "1746284582.123456"}, 0, 4},
		{"whole seconds as user", "json", "", "", []string{"-u=1746284582"}, 0, 4},
		{"user as timestamp", "compact", "", "", []string{"-U", "U123"}, 0, 4},
		{"enterprise user as timestamp", "json", "", "", []string{"--thread=10.000001", "-U=W123"}, 0, 4},
		{"no bound", "json", "", "", []string{"--inclusive"}, 0, 4},
		{"blank bound", "compact", "", "", []string{"-s", " ", "-i"}, 0, 4},
		{"invalid inclusive", "human", "", "", []string{"--inclusive=maybe"}, 0, 4},
		{"invalid metadata", "json", "", "", []string{"-m=maybe"}, 0, 4},
		{"conflicting thread", "json", "", "", []string{"--thread=10.000001", "--include-replies", "-i", "-m", "-s", "10.000001"}, 0, 4},
		{"repeated boundary", "compact", "1", "0", []string{"--until=20.000001", "--inclusive"}, 1, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method := strings.TrimPrefix(r.URL.Path, "/api/")
				if tc.calls == 0 {
					t.Error("invalid flags reached Slack")
				}
				if method != "conversations.history" && method != "conversations.replies" {
					writeSlackHTTPRecovery(t, w, r, method)
					return
				}
				calls.Add(1)
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				form := r.PostForm
				inclusive, oldest, latest, ts, limit := tc.inclusive, "", "", "", ""
				if tc.name == "channel and replies" {
					oldest, latest = "10.000001", "30.000001"
				}
				if tc.name == "repeated boundary" {
					latest = "20.000001"
				}
				if tc.name == "short flags" || tc.name == "cursor" {
					oldest = "10.000001"
				}
				if tc.name == "inclusive only" {
					latest = "30.000001"
				}
				if tc.name == "cursor" && form.Get("cursor") != "opaque+/=" {
					t.Error("cursor lost")
				}
				if tc.name == "thread" {
					oldest, ts = "10.000001", "10.000001"
				}
				if tc.name == "channel and replies" && method == "conversations.replies" {
					inclusive, oldest, latest, ts, limit = "0", "", "", "20.000001", "2"
				}
				if form.Get("channel") != "C123" || form.Get("inclusive") != inclusive || form.Get("include_all_metadata") != tc.metadata || form.Get("oldest") != oldest || form.Get("latest") != latest || form.Get("ts") != ts || form.Get("limit") != limit || (method == "conversations.replies") != (ts != "") {
					t.Errorf("unexpected %s request", method)
				}
				const parent = `{"type":"message","ts":"20.000001","text":"Review","reply_count":1,"metadata":{"event_type":"review","event_payload":{"id":9007199254740993}}}`
				if method == "conversations.replies" && tc.name != "thread" {
					writeJSON(w, `{"ok":true,"messages":[`+parent+`,{"type":"message","ts":"21.000001","text":"Approved","metadata":{"event_type":"approval","event_payload":{}}}]}`)
					return
				}
				if tc.name == "cursor" {
					writeJSON(w, `{"ok":true,"has_more":true,"messages":[`+parent+`],"response_metadata":{"next_cursor":"next+/="}}`)
					return
				}
				writeJSON(w, `{"ok":true,"has_more":true,"messages":[`+parent+`]}`)
			}))
			defer server.Close()
			args := append([]string{"history", "list", "--channel=C123", "--no-throttle", "--output=" + tc.mode}, tc.args...)
			out, stderr, err := runSlackBinary(t, binary, writePipeConfig(t), server.URL, "", args...)
			if exitCode(err) != int(tc.exit) || (stderr != "") != (tc.exit != 0 && tc.mode == "human") || calls.Load() != tc.calls {
				t.Fatalf("exit=%d requests=%d stdout=%s stderr=%s", exitCode(err), calls.Load(), out, stderr)
			}
			if tc.exit != 0 {
				switch tc.name {
				case "timestamp as user", "whole seconds as user", "user as timestamp", "enterprise user as timestamp":
					if !strings.Contains(out+stderr, "--user (-u)") || !strings.Contains(out+stderr, "--until (-U)") {
						t.Fatalf("missing migration guidance: %s%s", out, stderr)
					}
				}
				if tc.mode == "human" && out != "" || tc.mode != "human" && !strings.Contains(out, `"data":null`) {
					t.Fatal(out)
				}
				return
			}
			if tc.mode == "human" {
				if !strings.Contains(out, "Review") || strings.Contains(out, "9007199254740993") || strings.Contains(out, "next_inclusive=false") != (tc.inclusive == "1") {
					t.Fatal(out)
				}
				return
			}
			var frame struct {
				Data json.RawMessage `json:"data"`
			}
			if tc.mode == "json" {
				if err := json.Unmarshal([]byte(out), &frame); err != nil {
					t.Fatal(err)
				}
				out = string(frame.Data)
			}
			var data struct {
				Messages []struct {
					Metadata json.RawMessage `json:"metadata"`
					Replies  []struct {
						Metadata json.RawMessage `json:"metadata"`
					} `json:"replies"`
				} `json:"messages"`
				Pagination map[string]json.RawMessage `json:"pagination"`
			}
			if err := json.Unmarshal([]byte(out), &data); err != nil || len(data.Messages) != 1 {
				t.Fatal(out)
			}
			msg := data.Messages[0]
			if tc.name == "cursor" {
				if string(data.Pagination["next_cursor"]) != `"next+/="` || data.Pagination["next_inclusive"] != nil || data.Pagination["next_until"] != nil {
					t.Fatal(out)
				}
			} else {
				key := "next_until"
				if tc.name == "thread" {
					key = "next_since"
				}
				if string(data.Pagination[key]) != `"20.000001"` || (string(data.Pagination["next_inclusive"]) == "false") != (tc.inclusive == "1") {
					t.Fatal(out)
				}
			}
			if tc.metadata == "0" {
				if msg.Metadata != nil {
					t.Fatal("unsolicited metadata")
				}
				return
			}
			if string(msg.Metadata) != `{"event_type":"review","event_payload":{"id":9007199254740993}}` {
				t.Fatal(out)
			}
			if tc.calls == 2 && (len(msg.Replies) != 1 || string(msg.Replies[0].Metadata) != `{"event_type":"approval","event_payload":{}}`) {
				t.Fatal(out)
			}
		})
	}
}
