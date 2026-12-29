package live_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
)

// Only compare fields consumed by these journeys. Keep the list independent
// of the fixture so adding, dropping or nulling a selected field fails both ways.
var contractFields = map[string][]string{
	"":          {"ok", "error", "errors", "warning", "needed", "provided", "team_id", "user_id", "channel", "user", "type", "message", "messages", "has_more", "ts", "text", "scheduled_message_id", "post_at"},
	"channel":   {"id", "name", "is_private", "is_member", "is_archived"},
	"user":      {"id", "name", "deleted"},
	"message":   {"type", "ts", "user", "text", "reactions"},
	"reactions": {"name", "count", "users"},
}

type contractRefs struct {
	team, actor, channel, ts, marker string
	scheduledID, text                string
	postAt                           int64
	scopes                           []string
}

func (refs contractRefs) fallbackText() string {
	return strings.Replace(refs.text, "\n\n", "  ", 1)
}

// Return only a fixed field path. Response values, unexpected keys and
// unmarshal errors may identify a workspace or contain user content.
func (refs contractRefs) difference(body []byte, fixture string) string {
	var got, want map[string]any
	if json.Unmarshal(body, &got) != nil || json.Unmarshal([]byte(fixture), &want) != nil || got == nil || want == nil {
		return "envelope"
	}
	if metadata, ok := got["response_metadata"].(map[string]any); ok {
		for _, key := range []string{"warnings", "messages"} {
			if _, present := metadata[key]; present {
				return "response_metadata." + key
			}
		}
	}
	if refs.text == "" && (fixture == slackfixture.PostMessage || fixture == slackfixture.UpdateMessage || fixture == slackfixture.ScheduleMessage) {
		return "text"
	}
	return refs.compare("", got, want)
}

func (refs contractRefs) compare(field string, got, want any) string {
	switch expected := want.(type) {
	case map[string]any:
		actual, ok := got.(map[string]any)
		if !ok {
			return "object"
		}
		if field == "messages" {
			field = "message"
		}
		keys := contractFields[field]
		if len(keys) == 0 {
			return "unknown object"
		}
		for key := range expected {
			if !slices.Contains(keys, key) {
				return "unverified fixture field"
			}
		}
		for _, key := range keys {
			a, present := actual[key]
			b, required := expected[key]
			if present != required {
				return key
			}
			if required {
				if diff := refs.compare(key, a, b); diff != "" {
					return key + "." + diff
				}
			}
		}
		return ""
	case []any:
		actual, ok := got.([]any)
		if !ok || len(actual) != len(expected) {
			return "array"
		}
		for i, v := range expected {
			if diff := refs.compare(field, actual[i], v); diff != "" {
				return diff
			}
		}
		return ""
	case float64:
		if field == "post_at" {
			if expected != 1780000000 || refs.postAt <= 0 || got != float64(refs.postAt) {
				return "value"
			}
			return ""
		}
	case string:
		value, ok := got.(string)
		if !ok || value == "" {
			return "string"
		}
		switch expected {
		case "T123":
			want = refs.team
		case "U123":
			want = refs.actor
		case "C123":
			want = refs.channel
		case "1746284582.000001":
			want = refs.ts
		case "Q123":
			want = refs.scheduledID
		case "Release review", "Release review approved", "Queued review":
			if refs.text != "" {
				firstLine, _, _ := strings.Cut(refs.text, "\n")
				if expected+" "+refs.marker != firstLine {
					return "fixture text"
				}
				want = refs.fallbackText()
				break
			}
			if refs.marker == "" || !strings.Contains(value, refs.marker) || !strings.Contains(value, expected) {
				return "marker"
			}
			return ""
		case "review", "reviewer":
			if field == "name" || field == "user" {
				return ""
			}
		case "users:read":
			if field == "provided" && slices.Contains(refs.scopes, expected) && slices.Equal(slices.Sorted(strings.SplitSeq(value, ",")), slices.Sorted(slices.Values(refs.scopes))) {
				return ""
			}
			return "grants"
		}
	}
	if !reflect.DeepEqual(got, want) {
		return "value"
	}
	return ""
}

func TestResponseContractDrift(t *testing.T) {
	refs := contractRefs{team: "T456", actor: "U456", channel: "C456", ts: "1750000000.000002", marker: "case-1", scopes: []string{"users:read", "chat:write"}}
	const live = `{"ok":true,"type":"message","channel":"C456","message":{"type":"message","ts":"1750000000.000002","user":"U456","text":"Release review case-1","reactions":[{"name":"eyes","count":1,"users":["U456"]}]}}`
	empty, _, _ := strings.Cut(live, `,"reactions"`)
	for _, tc := range []struct {
		name, body, fixture string
		match               bool
	}{
		{"auth", `{"ok":true,"team_id":"T456","user_id":"U456","user":"member"}`, slackfixture.Auth, true},
		{"missing auth name", `{"ok":true,"team_id":"T456","user_id":"U456"}`, slackfixture.Auth, false},
		{"wrong reaction fixture text", live, strings.Replace(slackfixture.ReactionsEyes, "Release review", "Queued review", 1), false},
		{"mapped identifiers", live, slackfixture.ReactionsEyes, true},
		{"additional private field", strings.Replace(live, `"ok":true`, `"ok":true,"private":"canary"`, 1), slackfixture.ReactionsEyes, true},
		{"missing reactions", empty + "}}", slackfixture.ReactionsEmpty, true},
		{"unexpected null", empty + `,"reactions":null}}`, slackfixture.ReactionsEmpty, false},
		{"unexpected empty array", empty + `,"reactions":[]}}`, slackfixture.ReactionsEmpty, false},
		{"missing list", empty + "}}", slackfixture.ReactionsEyes, false},
		{"wrong actor", strings.Replace(live, `["U456"]`, `["UOTHER"]`, 1), slackfixture.ReactionsEyes, false},
		{"wrong count", strings.Replace(live, `"count":1`, `"count":2`, 1), slackfixture.ReactionsEyes, false},
		{"wrong type", strings.Replace(live, `"count":1`, `"count":"1"`, 1), slackfixture.ReactionsEyes, false},
		{"unexpected warning", strings.Replace(live, `"ok":true`, `"ok":true,"warning":"canary"`, 1), slackfixture.ReactionsEyes, false},
		{"new diagnostics", `{"ok":false,"error":"thread_not_found","response_metadata":{"warnings":["canary"]}}`, slackfixture.ThreadMissing, false},
		{"different rejection", slackfixture.ThreadMissing, slackfixture.MessageMissing, false},
		{"exact grants", strings.Replace(slackfixture.ProfileScope, `"users:read"`, `"chat:write,users:read"`, 1), slackfixture.ProfileScope, true},
		{"missing grant", slackfixture.ProfileScope, slackfixture.ProfileScope, false},
		{"invalid body", `{"ok":`, slackfixture.Auth, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff := refs.difference([]byte(tc.body), tc.fixture)
			if (diff == "") != tc.match || strings.Contains(diff, "canary") {
				t.Errorf("unexpected comparison result, match=%t", diff == "")
			}
		})
	}
}

func TestAcknowledgementDrift(t *testing.T) {
	refs := contractRefs{marker: "case-1", actor: "U123", channel: "C123", ts: "1746284582.000001", scheduledID: "Q456", postAt: 1790000000, text: "Queued review case-1\n\n[case-1-created-2]"}
	schedule := `{"ok":true,"channel":"C123","scheduled_message_id":"Q456","post_at":1790000000,"message":{"type":"message","user":"U123","text":"Queued review case-1  [case-1-created-2]"}}`
	post := strings.Replace(slackfixture.PostMessage, "Release review", `Release review case-1  [case-1-created-1]`, 1)
	update := `{"ok":true,"channel":"C123","ts":"1746284582.000001","text":"Release review approved case-1","message":{"type":"message","user":"U123","text":"Release review approved case-1"}}`
	for _, tc := range []struct {
		name, body, fixture string
		match               bool
	}{
		{"wrong fixture time type", schedule, strings.Replace(slackfixture.ScheduleMessage, "1780000000", `"1780000000"`, 1), false},
		{"wrong fixture time", schedule, strings.Replace(slackfixture.ScheduleMessage, "1780000000", "1780000001", 1), false},
		{"wrong fixture text", schedule, strings.Replace(slackfixture.ScheduleMessage, "Queued review", "Release review", 1), false},
		{"schedule", schedule, slackfixture.ScheduleMessage, true},
		{"wrong scheduled ID", strings.Replace(schedule, "Q456", "Q789", 1), slackfixture.ScheduleMessage, false},
		{"null scheduled ID", strings.Replace(schedule, `"Q456"`, "null", 1), slackfixture.ScheduleMessage, false},
		{"wrong actor", strings.Replace(schedule, "U123", "U456", 1), slackfixture.ScheduleMessage, false},
		{"extra text", strings.Replace(schedule, "Queued review", "Queued review extra", 1), slackfixture.ScheduleMessage, false},
		{"missing time", strings.Replace(schedule, `"post_at":1790000000,`, "", 1), slackfixture.ScheduleMessage, false},
		{"null time", strings.Replace(schedule, "1790000000", "null", 1), slackfixture.ScheduleMessage, false},
		{"string time", strings.Replace(schedule, "1790000000", `"1790000000"`, 1), slackfixture.ScheduleMessage, false},
		{"wrong time", strings.Replace(schedule, "1790000000", "1790000001", 1), slackfixture.ScheduleMessage, false},
		{"update", update, slackfixture.UpdateMessage, true},
		{"unexpected nested timestamp", strings.Replace(update, `"message":{`, `"message":{"ts":"1746284582.000001",`, 1), slackfixture.UpdateMessage, false},
		{"missing nested type", strings.Replace(update, `"type":"message",`, "", 1), slackfixture.UpdateMessage, false},
		{"wrong text", strings.Replace(update, "approved", "approved extra", 1), slackfixture.UpdateMessage, false},
		{"wrong nested text", strings.Replace(update, `"text":"Release review approved case-1"}}`, `"text":null}}`, 1), slackfixture.UpdateMessage, false},
		{"delete", slackfixture.DeleteMessage, slackfixture.DeleteMessage, true},
		{"wrong channel", strings.Replace(slackfixture.DeleteMessage, "C123", "C456", 1), slackfixture.DeleteMessage, false},
		{"post", post, slackfixture.PostMessage, true},
		{"wrong creation suffix", strings.Replace(post, "created-1", "created-9", 1), slackfixture.PostMessage, false},
		{"wrong post fixture text", post, strings.Replace(slackfixture.PostMessage, "Release review", "Queued review", 1), false},
		{"missing timestamp", strings.Replace(post, `"ts":"1746284582.000001",`, "", 1), slackfixture.PostMessage, false},
		{"numeric timestamp", strings.Replace(post, `"1746284582.000001"`, "1746284582.000001", 1), slackfixture.PostMessage, false},
		{"missing acknowledgement", `{}`, slackfixture.Acknowledged, false},
		{"null acknowledgement", `{"ok":null}`, slackfixture.Acknowledged, false},
		{"string acknowledgement", `{"ok":"true"}`, slackfixture.Acknowledged, false},
		{"negative acknowledgement", `{"ok":false}`, slackfixture.Acknowledged, false},
		{"wrong nested timestamp", strings.Replace(post, `"ts":"1746284582.000001","text"`, `"ts":"canary","text"`, 1), slackfixture.PostMessage, false},
		{"unexpected timestamp", strings.Replace(slackfixture.Acknowledged, "}", `,"ts":"canary"}`, 1), slackfixture.Acknowledged, false},
		{"unknown private field", `{"ok":true,"canary":null}`, slackfixture.Acknowledged, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := refs
			switch tc.fixture {
			case slackfixture.PostMessage:
				r.text = "Release review case-1\n\n[case-1-created-1]"
			case slackfixture.UpdateMessage:
				r.text = "Release review approved case-1"
			}
			diff := r.difference([]byte(tc.body), tc.fixture)
			if (diff == "") != tc.match || strings.Contains(diff, "canary") {
				t.Errorf("unexpected comparison result, match=%t", diff == "")
			}
		})
	}
}

func TestMessageFallbackDrift(t *testing.T) {
	refs := contractRefs{marker: "case-1", actor: "U123", channel: "C123", ts: "1746284582.000001", text: "Release review case-1\n\n[case-1-created-1]"}
	for name, fixture := range map[string]string{"post": slackfixture.PostMessage, "history": slackfixture.History, "reactions": slackfixture.ReactionsEmpty} {
		for _, tc := range []struct {
			name, separator string
			match           bool
		}{
			{"two spaces", "  ", true},
			{"original", `\n\n`, false},
			{"newline", `\n`, false},
			{"one space", " ", false},
			{"three spaces", "   ", false},
			{"wrong text", "  extra ", false},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				body := strings.Replace(fixture, "Release review", "Release review case-1"+tc.separator+"[case-1-created-1]", 1)
				if (refs.difference([]byte(body), fixture) == "") != tc.match {
					t.Error("unexpected fallback comparison")
				}
			})
		}
	}
}
