package slackresponse_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/slackresponse"
	slackgo "github.com/slack-go/slack"
)

func TestCheckRejectsAmbiguousAcknowledgements(t *testing.T) {
	for _, body := range []string{
		`{"ok":false,"ok":true}`, `{"ok":false,"OK":true}`, `{"OK":true}`, `{"o_k":true}`,
		`{"ok":true,"error":"private","error":""}`, `{"ok":true,"ERROR":"private"}`,
		`{"ok":true,"error":null}`, `{"ok":true,"OK":false}`,
		`{"ok":false,"error":"  "}`, `{"ok":true,"channel":{"id":"D1","id":"D2"}}`,
		`{"ok":true}{"ok":false}`,
	} {
		err := slackresponse.Check([]byte(body))
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("accepted an ambiguous response or disclosed its contents: %s", body)
		}
	}
}

func TestCheckPreservesSlackRejection(t *testing.T) {
	err := slackresponse.Check([]byte(`{"ok":false,"error":"missing_scope","needed":"search:read","response_metadata":{"messages":["missing permission"]}}`))
	rejection, ok := errors.AsType[slackgo.SlackErrorResponse](err)
	if !ok || rejection.Err != "missing_scope" || rejection.Needed != "search:read" || len(rejection.ResponseMetadata.Messages) != 1 {
		t.Fatal("lost Slack error details")
	}
}
