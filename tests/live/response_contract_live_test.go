//go:build live

package live_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/matcra587/slack-cli/internal/testutil/slackfixture"
	slack "github.com/slack-go/slack"
)

func TestLiveResponseContracts(t *testing.T) {
	r, s := setupLive(t)
	refs := contractRefs{team: r.plan.TeamID, actor: r.plan.ActorID, channel: r.plan.PublicChannel, marker: r.plan.RunID, scopes: s.scopes}
	check := func(t *testing.T, method, fixture, code string, call func(context.Context) error) {
		t.Helper()
		var probe contractProbe
		err := call(context.WithValue(r.ctx, contractProbeKey{}, &probe))
		if probe.calls != 1 || probe.method != method {
			t.Fatalf("%s did not return exactly one complete response", method)
		}
		if diff := refs.difference(probe.body, fixture); diff != "" {
			t.Fatalf("%s fixture drift at %s", method, diff)
		}
		if (code == "" && err != nil) || (code != "" && !isSlackError(err, code)) {
			t.Fatalf("%s SDK outcome changed", method)
		}
		t.Logf("matched %s", method)
	}
	check(t, "auth.test", slackfixture.Auth, "", func(ctx context.Context) error {
		_, err := s.client.AuthTestContext(ctx)
		return err
	})
	check(t, "conversations.info", slackfixture.Channel, "", func(ctx context.Context) error {
		_, err := s.client.GetConversationInfoContext(ctx, &slack.GetConversationInfoInput{ChannelID: refs.channel})
		return err
	})
	check(t, "users.info", slackfixture.User, "", func(ctx context.Context) error {
		_, err := s.client.GetUserInfoContext(ctx, refs.actor)
		return err
	})
	if !t.Run("profile scope", func(t *testing.T) {
		if slices.Contains(s.scopes, "users.profile:read") {
			t.Skip("missing_scope unverified with a granted profile scope")
		}
		check(t, "users.profile.get", slackfixture.ProfileScope, "missing_scope", func(ctx context.Context) error {
			_, err := s.client.GetUserProfileContext(ctx, &slack.GetUserProfileParameters{UserID: refs.actor})
			return err
		})
	}) {
		return
	}
	t.Run("message lifecycle", func(t *testing.T) {
		write := contractWriter(t, r, &refs)
		compare := func(method, fixture string, body []byte) {
			t.Helper()
			if diff := refs.difference(body, fixture); diff != "" {
				t.Fatalf("%s fixture drift at %s", method, diff)
			}
			t.Logf("matched %s", method)
		}
		post := write("chat.postMessage", "send", "", "Release review "+r.plan.RunID)
		parent := lastReceipt(t, r)
		refs.ts = parent.TS
		readMessage(t, r, s, parent, refs.fallbackText())
		compare("chat.postMessage", slackfixture.PostMessage, post)
		history := func(ctx context.Context) error {
			_, err := s.client.GetConversationHistoryContext(ctx, &slack.GetConversationHistoryParameters{ChannelID: refs.channel, Oldest: refs.ts, Latest: refs.ts, Inclusive: true, Limit: 1})
			return err
		}
		reactions := func(ctx context.Context) error {
			_, err := s.client.GetReactionsContext(ctx, slack.NewRefToMessage(refs.channel, refs.ts), slack.GetReactionsParameters{Full: true})
			return err
		}
		check(t, "conversations.history", slackfixture.History, "", history)
		check(t, "reactions.get", slackfixture.ReactionsEmpty, "", reactions)
		assertCLIReactions(t, r, parent, false)
		add := write("reactions.add", "add", refs.ts, "")
		reaction := lastReceipt(t, r)
		check(t, "reactions.get", slackfixture.ReactionsEyes, "", reactions)
		assertCLIReactions(t, r, parent, true)
		compare("reactions.add", slackfixture.Acknowledged, add)
		remove := write("reactions.remove", "remove", refs.ts, "")
		check(t, "reactions.get", slackfixture.ReactionsEmpty, "", reactions)
		assertCLIReactions(t, r, parent, false)
		if r.markAbsent(reaction) != nil {
			t.Fatal("could not retain reaction absence proof")
		}
		compare("reactions.remove", slackfixture.Acknowledged, remove)
		edit := write("chat.update", "edit", refs.ts, "Release review approved "+r.plan.RunID)
		readMessage(t, r, s, parent, refs.fallbackText())
		compare("chat.update", slackfixture.UpdateMessage, edit)
		schedule := write("chat.scheduleMessage", "schedule", "", "Queued review "+r.plan.RunID)
		scheduled := lastReceipt(t, r)
		refs.scheduledID = scheduled.ScheduledID
		row := assertCLIScheduled(t, r, s, scheduled, true)
		if row.Text != refs.text || row.PostAt <= 0 {
			t.Fatal("independent schedule verification failed")
		}
		refs.postAt = int64(row.PostAt)
		compare("chat.scheduleMessage", slackfixture.ScheduleMessage, schedule)
		cancel := write("chat.deleteScheduledMessage", "cancel", refs.scheduledID, "")
		assertCLIScheduled(t, r, s, scheduled, false)
		compare("chat.deleteScheduledMessage", slackfixture.Acknowledged, cancel)
		var deleted []byte
		verifyMessageDeletion(t, r, s, parent, func() {
			deleted = write("chat.delete", "delete", refs.ts, "")
		})
		compare("chat.delete", slackfixture.DeleteMessage, deleted)
		check(t, "conversations.history", slackfixture.HistoryEmpty, "", history)
		check(t, "reactions.get", slackfixture.MessageMissing, "message_not_found", reactions)
		check(t, "conversations.replies", slackfixture.ThreadMissing, "thread_not_found", func(ctx context.Context) error {
			_, _, _, err := s.client.GetConversationRepliesContext(ctx, &slack.GetConversationRepliesParameters{ChannelID: refs.channel, Timestamp: refs.ts, Limit: 1})
			return err
		})
	})
}

func contractWriter(t *testing.T, r *liveRunner, refs *contractRefs) func(string, string, string, string) []byte {
	t.Helper()
	var token string
	for _, value := range r.env {
		if after, ok := strings.CutPrefix(value, "SLICK_LIVE_ACCESS_TOKEN="); ok {
			token = after
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	upstream := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(method, op, target, body string) []byte {
		t.Helper()
		text := body
		if op == "send" || op == "schedule" {
			text = fmt.Sprintf("%s\n\n[%s-created-%d]", body, r.plan.RunID, r.sequence+1)
		}
		if text != "" {
			refs.text = text
		}
		relay, err := newWriteRelay(token, "https://slack.com/api/", r.plan, upstream, method, target, text)
		if err != nil {
			t.Fatalf("%s relay setup failed", method)
		}
		env := r.env
		r.env = append(slices.Clone(env), "SLACK_CLI_BASE_URL="+relay.server.URL)
		defer func() { r.env = env }()
		func() {
			defer relay.server.Close()
			liveCall(t, r, op, r.plan.PublicChannel, target, body)
		}()
		raw, err := relay.writeResponse()
		if err != nil {
			t.Fatalf("%s did not return exactly one complete response", method)
		}
		return raw
	}
}
