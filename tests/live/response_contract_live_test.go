//go:build live

package live_test

import (
	"context"
	"slices"
	"testing"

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
		liveCall(t, r, "send", refs.channel, "", "Release review "+r.plan.RunID)
		parent := lastReceipt(t, r)
		refs.ts = parent.TS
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
		liveCall(t, r, "add", refs.channel, refs.ts, "")
		reaction := lastReceipt(t, r)
		check(t, "reactions.get", slackfixture.ReactionsEyes, "", reactions)
		assertCLIReactions(t, r, parent, true)
		liveCall(t, r, "remove", refs.channel, refs.ts, "")
		check(t, "reactions.get", slackfixture.ReactionsEmpty, "", reactions)
		assertCLIReactions(t, r, parent, false)
		if r.markAbsent(reaction) != nil {
			t.Fatal("could not retain reaction absence proof")
		}
		deleteOwnedMessages(t, r, s)
		check(t, "conversations.history", slackfixture.HistoryEmpty, "", history)
		check(t, "reactions.get", slackfixture.MessageMissing, "message_not_found", reactions)
		check(t, "conversations.replies", slackfixture.ThreadMissing, "thread_not_found", func(ctx context.Context) error {
			_, _, _, err := s.client.GetConversationRepliesContext(ctx, &slack.GetConversationRepliesParameters{ChannelID: refs.channel, Timestamp: refs.ts, Limit: 1})
			return err
		})
	})
}
