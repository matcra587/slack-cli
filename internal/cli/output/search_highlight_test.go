package output

import (
	"slices"
	"testing"
)

func TestSearchPattern(t *testing.T) {
	for _, tc := range []struct {
		name, query, text string
		want              []string
	}{
		{"case and repeats", "café 速報", "CAFÉ 速報 Café", []string{"CAFÉ", "速報", "Café"}},
		{"literal punctuation", "C++ v1.2 [ok]", "c++ v1x2 v1.2 [OK]", []string{"c++", "v1.2", "[OK]"}},
		{"longest phrase", `ship "ship it"`, "Ship it, ship now", []string{"Ship it", "ship"}},
		{"filters", `in:news from:me after:2026-01-03 has:link`, "me news", nil},
		{"exclusions", `notes OR memo -draft -"work in progress"`, "draft notes or memo in progress", []string{"notes", "memo"}},
		{"empty", `"" " " -draft`, "draft stuff", nil},
		{"unclosed quote", `"incomplete phrase`, "incomplete phrase", nil},
		{"colons", "12:30 :wave: https://example.org", "12:30 :wave: https://example.org", []string{"12:30", ":wave:", "https://example.org"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			if pattern := searchPattern(tc.query); pattern != nil {
				got = pattern.FindAllString(tc.text, -1)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("highlighted %q, want %q", got, tc.want)
			}
		})
	}
}
