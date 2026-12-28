package ratelimit

import (
	"strings"
	"sync"

	"github.com/matcra587/slack-cli/internal/slackcatalog"
)

type Tier string

const (
	Tier1       Tier = "tier1"
	Tier2       Tier = "tier2"
	Tier3       Tier = "tier3"
	Tier4       Tier = "tier4"
	TierSpecial Tier = "special"
	TierUnknown Tier = "unknown"
)

var methodTiers = sync.OnceValue(func() map[string]Tier {
	tiers := map[string]Tier{"t1": Tier1, "t2": Tier2, "t3": Tier3, "t4": Tier4, "t5": TierSpecial}
	methods := make(map[string]Tier)
	for _, method := range slackcatalog.All() {
		if tier, ok := tiers[method.RateLimit]; ok {
			methods[method.Name] = tier
		}
	}
	return methods
})

func TierForMethod(method string) Tier {
	if tier, ok := methodTiers()[method]; ok {
		return tier
	}
	if strings.HasPrefix(method, "admin.") {
		return Tier1
	}
	return TierUnknown
}
