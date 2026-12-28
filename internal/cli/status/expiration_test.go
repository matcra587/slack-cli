package status

import (
	"testing"
	"time"
)

func TestStatusExpirationRequiresFutureSecond(t *testing.T) {
	now := time.Unix(1_800_000_000, 750_000_000).UTC()
	for _, tc := range []struct {
		name    string
		in      time.Duration
		until   string
		want    int64
		invalid bool
	}{
		{name: "unset"},
		{name: "no expiry", until: "0"},
		{name: "negative Unix", until: "-1", invalid: true},
		{name: "past Unix", until: "1799999999", invalid: true},
		{name: "current Unix", until: "1800000000", invalid: true},
		{name: "next Unix", until: "1800000001", want: 1_800_000_001},
		{name: "epoch", until: "1970-01-01T00:00:00Z", invalid: true},
		{name: "later in current second", until: now.Add(100 * time.Millisecond).Format(time.RFC3339Nano), invalid: true},
		{name: "next second with offset", until: now.Add(time.Second).In(time.FixedZone("east", 3600)).Format(time.RFC3339Nano), want: 1_800_000_001},
		{name: "negative relative", until: "+-1s", invalid: true},
		{name: "zero relative", until: "+0s", invalid: true},
		{name: "relative rounds down", until: "+249ms", invalid: true},
		{name: "relative crosses second", until: "+250ms", want: 1_800_000_001},
		{name: "duration rounds down", in: 249 * time.Millisecond, invalid: true},
		{name: "duration crosses second", in: 250 * time.Millisecond, want: 1_800_000_001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseStatusExpiration(now, tc.in, tc.until)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("expiration = %d, err = %v, want %d, invalid = %v", got, err, tc.want, tc.invalid)
			}
		})
	}
}
