package live_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackutilsx"
)

var writeBody = regexp.MustCompile(`^[a-zA-Z0-9 -]+$`)

func validWriteText(method, runID, text string) bool {
	body := text
	if method != "chat.update" {
		var marker string
		body, marker, _ = strings.Cut(text, "\n\n["+runID+"-created-")
		sequence, err := strconv.Atoi(strings.TrimSuffix(marker, "]"))
		if err != nil || sequence <= 0 || marker != strconv.Itoa(sequence)+"]" {
			return false
		}
	}
	return strings.Contains(body, runID) && strings.TrimSpace(body) == body && writeBody.MatchString(body)
}

type writeGuard struct {
	method   string
	expected url.Values
	response []byte
}

func newWriteRelay(token, base string, plan livePlan, upstream *http.Client, method, target, text string) (*faultRelay, error) {
	if plan.RunID == "" || !validID(plan.PublicChannel, "C") || upstream == nil {
		return nil, errLiveSafety
	}
	expected := url.Values{"token": {token}, "channel": {plan.PublicChannel}}
	switch method {
	case "chat.postMessage", "chat.scheduleMessage":
		if target != "" {
			return nil, errLiveSafety
		}
	case "chat.update", "chat.delete", "reactions.add", "reactions.remove":
		if !slackTS.MatchString(target) {
			return nil, errLiveSafety
		}
		if method == "reactions.add" || method == "reactions.remove" {
			expected.Set("name", "eyes")
			expected.Set("timestamp", target)
		} else {
			expected.Set("ts", target)
		}
	case "chat.deleteScheduledMessage":
		if !validID(target, "Q") {
			return nil, errLiveSafety
		}
		expected.Set("scheduled_message_id", target)
		expected.Set("as_user", "true")
	default:
		return nil, errLiveSafety
	}
	switch method {
	case "chat.postMessage", "chat.scheduleMessage", "chat.update":
		if !validWriteText(method, plan.RunID, text) {
			return nil, errLiveSafety
		}
		escaped := slackutilsx.EscapeMessage(text)
		expected.Set("text", escaped)
		var sections []slack.Block
		for paragraph := range strings.SplitSeq(escaped, "\n\n") {
			sections = append(sections, slack.NewSectionBlock(slack.NewTextBlockObject("mrkdwn", paragraph, false, true), nil, nil))
		}
		blocks, err := json.Marshal(sections)
		if err != nil {
			return nil, errLiveSafety
		}
		expected.Set("blocks", string(blocks))
	default:
		if text != "" {
			return nil, errLiveSafety
		}
	}
	client := *upstream
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return startFaultRelay(token, "", base, plan, &client, &writeGuard{method: method, expected: expected})
}

func (g *writeGuard) matches(values url.Values) bool {
	if g.method == "chat.scheduleMessage" {
		at, err := strconv.ParseInt(values.Get("post_at"), 10, 64)
		delay := at - time.Now().Unix()
		if err != nil || values.Get("post_at") != strconv.FormatInt(at, 10) || delay < 88*60 || delay > 92*60 {
			return false
		}
		values.Del("post_at")
	}
	return values.Encode() == g.expected.Encode()
}

func (f *faultRelay) writeResponse() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.guard == nil || f.counts.Attempts != 1 || f.counts.Forwarded != 1 || f.counts.Rejected != 0 || len(f.guard.response) == 0 {
		return nil, errLiveSafety
	}
	return f.guard.response, nil
}

func (f *faultRelay) permalink(w http.ResponseWriter, in *http.Request, base string, upstream *http.Client) bool {
	payload, err := f.writeResponse()
	var ack struct{ Channel, TS string }
	expected := f.guard.expected
	token := expected.Get("token")
	if err != nil || f.guard.method != "chat.postMessage" || json.Unmarshal(payload, &ack) != nil {
		return false
	}
	if ack.Channel != expected.Get("channel") || !slackTS.MatchString(ack.TS) {
		return false
	}
	if in.URL.EscapedPath() != "/api/chat.getPermalink" || in.Method != http.MethodGet || in.ContentLength != 0 || len(in.Header.Values("Authorization")) != 1 || in.Header.Get("Authorization") != "Bearer "+token {
		return false
	}
	query := url.Values{"channel": {ack.Channel}, "message_ts": {ack.TS}}.Encode()
	if in.URL.RawQuery != query {
		return false
	}
	req, err := http.NewRequestWithContext(in.Context(), http.MethodGet, base+"chat.getPermalink?"+query, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := upstream.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil || len(body) > 8<<20 {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
	return true
}

func TestWriteRelay(t *testing.T) {
	const token = "xoxp-synthetic"
	const ts = "1746284582.000001"
	for _, row := range []struct {
		name, field, value string
		duplicate, fail    bool
	}{
		{name: "success"},
		{name: "foreign channel", field: "channel", value: "COTHER"},
		{name: "wrong target", field: "ts", value: "1746284582.000002"},
		{name: "extra attachment", field: "attachments", value: "[]"},
		{name: "foreign blocks", field: "blocks", value: "[]"},
		{name: "absent blocks", field: "blocks"},
		{name: "changed text", field: "text", value: "other"},
		{name: "duplicate", duplicate: true},
		{name: "Slack error", fail: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := syntheticPlan(t)
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if row.fail {
					_, _ = io.WriteString(w, `{"ok":false}`)
					return
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer upstream.Close()
			relay, err := newWriteRelay(token, upstream.URL+"/api/", p, upstream.Client(), "chat.update", ts, p.RunID)
			if err != nil {
				t.Fatal(err)
			}
			defer relay.server.Close()
			values := url.Values{"token": {token}, "channel": {p.PublicChannel}, "ts": {ts}, "text": {p.RunID}}
			values.Set("blocks", relay.guard.expected.Get("blocks"))
			if row.field == "blocks" && row.value == "" {
				values.Del("blocks")
			} else if row.field != "" {
				values.Set(row.field, row.value)
			}
			attempts := 1
			if row.duplicate {
				attempts++
			}
			for range attempts {
				resp, err := http.PostForm(relay.server.URL+"/api/chat.update", values)
				if err != nil {
					t.Fatal("local write failed")
				}
				_ = resp.Body.Close()
			}
			relay.server.Close()
			payload, err := relay.writeResponse()
			want := int32(1)
			if row.field != "" {
				want = 0
			}
			success := want == 1 && !row.duplicate && !row.fail
			if calls.Load() != want || (err == nil) != success || (success && string(payload) != `{"ok":true}`) {
				t.Fatal("unexpected relay result")
			}
		})
	}
}

func TestWriteRelaySchedule(t *testing.T) {
	p := syntheticPlan(t)
	text := "Review update " + p.RunID + "\n\n[" + p.RunID + "-created-17]"
	relay, err := newWriteRelay("synthetic", "http://127.0.0.1/api/", p, http.DefaultClient, "chat.scheduleMessage", "", text)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.server.Close()
	for _, minutes := range []int{5, 90, 180} {
		values, _ := url.ParseQuery(relay.guard.expected.Encode())
		values.Set("post_at", strconv.FormatInt(time.Now().Add(time.Duration(minutes)*time.Minute).Unix(), 10))
		if relay.guard.matches(values) != (minutes == 90) {
			t.Fatalf("unexpected schedule decision at %d minutes", minutes)
		}
	}
}

func TestWriteRelayPermalink(t *testing.T) {
	const token = "synthetic"
	const ts = "1746284582.000001"
	const query = "?channel=CTEST&message_ts=" + ts
	for _, row := range []struct {
		name, path, bearer, channel string
		beforePost, allow           bool
	}{
		{name: "approved", path: query, bearer: token, channel: "CTEST", allow: true},
		{name: "before post", path: query, bearer: token, beforePost: true},
		{name: "foreign response", path: query, bearer: token, channel: "COTHER"},
		{name: "wrong timestamp", path: query + "1", bearer: token, channel: "CTEST"},
		{name: "extra query", path: query + "&extra=1", bearer: token, channel: "CTEST"},
		{name: "wrong token", path: query, bearer: "other", channel: "CTEST"},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := syntheticPlan(t)
			var reads atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					reads.Add(1)
					if r.URL.RequestURI() != "/api/chat.getPermalink"+query || r.Header.Get("Authorization") != "Bearer "+token {
						t.Error("unexpected permalink request")
					}
					_, _ = io.WriteString(w, `{"ok":true}`)
					return
				}
				_, _ = io.WriteString(w, `{"ok":true,"channel":"`+row.channel+`","ts":"`+ts+`"}`)
			}))
			defer upstream.Close()
			base := upstream.URL + "/api/"
			text := "Review " + p.RunID + "\n\n[" + p.RunID + "-created-37]"
			relay, err := newWriteRelay(token, base, p, upstream.Client(), "chat.postMessage", "", text)
			if err != nil {
				t.Fatal(err)
			}
			defer relay.server.Close()
			if !row.beforePost {
				resp, err := http.PostForm(relay.server.URL+"/api/chat.postMessage", relay.guard.expected)
				if err != nil {
					t.Fatal("local post failed")
				}
				_ = resp.Body.Close()
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, relay.server.URL+"/api/chat.getPermalink"+row.path, nil)
			if err != nil {
				t.Fatal("local request setup failed")
			}
			req.Header.Set("Authorization", "Bearer "+row.bearer)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal("local lookup failed")
			}
			_ = resp.Body.Close()
			relay.server.Close()
			_, err = relay.writeResponse()
			if (resp.StatusCode == http.StatusOK) != row.allow || (reads.Load() == 1) != row.allow || (err == nil) != row.allow {
				t.Fatal("unexpected permalink authorization")
			}
		})
	}
}

func TestWriteRelayRejectsUnsafeSetup(t *testing.T) {
	p := syntheticPlan(t)
	const base = "http://127.0.0.1/api/"
	body := "Review " + p.RunID + "\n\n[" + p.RunID + "-created-"
	for _, text := range []string{body + "0]", body + "01]", body + "1] extra", body + "1]\n", p.RunID, "<@UOTHER> " + body + "2]"} {
		if relay, err := newWriteRelay("synthetic", base, p, http.DefaultClient, "chat.postMessage", "", text); err == nil {
			relay.server.Close()
			t.Fatal("unsafe content accepted")
		}
	}
	if relay, err := newWriteRelay("synthetic", "https://slack.com.example/api/", p, http.DefaultClient, "chat.postMessage", "", body+"1]"); err == nil {
		relay.server.Close()
		t.Fatal("unapproved destination accepted")
	}
}
