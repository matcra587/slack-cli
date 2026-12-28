// Package slackresponse checks Slack Web API replies before callers use their data.
package slackresponse

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"strings"

	slackgo "github.com/slack-go/slack"
)

// ErrMissingIdentity means an acknowledged auth.test supplied no identity to verify.
var ErrMissingIdentity = errors.New("slack returned no authenticated identity")

var errInvalid = errors.New("slack returned an invalid acknowledgement")

// Check requires one unambiguous acknowledgement. The SDK accepts missing
// fields and folds field names. Reject aliases before the two decoders can
// disagree about success, and let jsontext reject duplicate keys.
func Check(body []byte) error {
	d := jsontext.NewDecoder(bytes.NewReader(body))
	if start, err := d.ReadToken(); err != nil || start.Kind() != '{' {
		return errInvalid
	}
	var ok jsontext.Kind
	var hasDetails bool
	for d.PeekKind() == '"' {
		key, err := d.ReadToken()
		if err != nil {
			return errInvalid
		}
		switch name := key.String(); name {
		case "ok":
			ok = d.PeekKind()
		case "error":
			if d.PeekKind() != '"' {
				return errInvalid
			}
			hasDetails = true
		case "needed", "provided", "response_metadata":
			hasDetails = true
		default:
			if strings.EqualFold(name, "ok") || strings.EqualFold(name, "error") {
				return errInvalid
			}
		}
		if d.SkipValue() != nil {
			return errInvalid
		}
	}
	if end, err := d.ReadToken(); err != nil || end.Kind() != '}' || !errors.Is(d.SkipValue(), io.EOF) {
		return errInvalid
	}
	if ok == 't' && !hasDetails {
		return nil
	}
	// This SDK envelope also accepts the empty errors object Slack returns
	// from conversations.kick alongside ordinary response metadata.
	var response slackgo.KickUserFromConversationSlackResponse
	if (ok != 't' && ok != 'f') || json.Unmarshal(body, &response) != nil {
		return errInvalid
	}
	if (response.Ok && response.Error != "") || (!response.Ok && strings.TrimSpace(response.Error) == "") {
		return errInvalid
	}
	return response.Err()
}
