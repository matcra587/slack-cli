package blockkit_test

import (
	"encoding/json"
	"testing"

	"github.com/matcra587/slack-cli/internal/blockkit"
)

func TestAttributionBlockBuildsContextBlock(t *testing.T) {
	block := blockkit.AttributionBlock(":robot_face:", "agent mode")

	raw, err := json.Marshal(block)
	if err != nil {
		t.Fatalf("Marshal returned error: %v", err)
	}

	want := `{"type":"context","elements":[{"type":"mrkdwn","text":":robot_face: _Sent via slack-cli (agent mode)_","verbatim":true}]}`
	if string(raw) != want {
		t.Fatalf("attribution JSON = %s\nwant             = %s", raw, want)
	}
}

func TestAttributionEscapesControlsOnce(t *testing.T) {
	context := blockkit.AttributionBlockWithMessage("<!here>", "Check & <@U123>")
	text := context.ContextElements.Elements[0].(*blockkit.TextObject)
	if !text.Verbatim || text.Text != "&lt;!here&gt; _Check &amp; &lt;@U123&gt;_" {
		t.Fatalf("attribution = %+v", text)
	}
}
