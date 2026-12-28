package ratelimit_test

import (
	"testing"

	"github.com/matcra587/slack-cli/internal/ratelimit"
	"github.com/matcra587/slack-cli/internal/slackcatalog"
)

func TestTierForMethodUsesSlackEndpointLookup(t *testing.T) {
	tests := map[string]ratelimit.Tier{
		"auth.test":               ratelimit.TierSpecial,
		"chat.postMessage":        ratelimit.TierSpecial,
		"chat.scheduleMessage":    ratelimit.Tier3,
		"conversations.list":      ratelimit.Tier2,
		"pins.list":               ratelimit.Tier2,
		"reactions.add":           ratelimit.Tier3,
		"reactions.get":           ratelimit.Tier3,
		"reactions.remove":        ratelimit.Tier2,
		"users.info":              ratelimit.Tier4,
		"users.list":              ratelimit.Tier2,
		"admin.conversations.foo": ratelimit.Tier1,
		"unknown.method":          ratelimit.TierUnknown,
	}

	for method, want := range tests {
		t.Run(method, func(t *testing.T) {
			if got := ratelimit.TierForMethod(method); got != want {
				t.Fatalf("TierForMethod(%q) = %q, want %q", method, got, want)
			}
		})
	}
}

func TestEveryPublishedRateTier(t *testing.T) {
	tiers := map[string]ratelimit.Tier{"t1": ratelimit.Tier1, "t2": ratelimit.Tier2, "t3": ratelimit.Tier3, "t4": ratelimit.Tier4, "t5": ratelimit.TierSpecial}
	for _, m := range slackcatalog.All() {
		if m.RateLimit == "" {
			continue
		}
		if got, want := ratelimit.TierForMethod(m.Name), tiers[m.RateLimit]; want == "" || got != want {
			t.Errorf("%s: got %s for published tier %s", m.Name, got, m.RateLimit)
		}
	}
}
