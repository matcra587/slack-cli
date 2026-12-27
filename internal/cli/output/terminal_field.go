package output

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gechr/clog"
)

func unsafeTerminalRune(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
}

// TerminalField escapes untrusted single-line values before applying styles.
func TerminalField(value string) string {
	if strings.IndexFunc(value, unsafeTerminalRune) < 0 {
		return value
	}
	var b strings.Builder
	for _, r := range value {
		if unsafeTerminalRune(r) {
			escaped := strconv.QuoteRune(r)
			b.WriteString(escaped[1 : len(escaped)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *CommandContext) LinkField(event *clog.Event, key, target, label string) *clog.Event {
	label = TerminalField(label)
	if !utf8.ValidString(target) || strings.IndexFunc(target, unsafeTerminalRune) >= 0 {
		return event.Str(key, label)
	}
	return event.Link(key, target, c.HyperlinkText(label))
}
