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
	"":          {"ok", "error", "errors", "warning", "needed", "provided", "team_id", "user_id", "channel", "user", "type", "message", "messages", "has_more"},
	"channel":   {"id", "name", "is_private", "is_member", "is_archived"},
	"user":      {"id", "name", "deleted"},
	"message":   {"type", "ts", "user", "text", "reactions"},
	"reactions": {"name", "count", "users"},
}

type contractRefs struct {
	team, actor, channel, ts, marker string
	scopes                           []string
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
		case "Release review":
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
