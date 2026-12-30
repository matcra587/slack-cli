package output

import (
	"encoding/json"
	"strings"
	"testing"

	slackgo "github.com/slack-go/slack"
)

// TestSearchMessageFromSlack_PreservesNonEmptyText guards against an
// over-eager fallback: when Slack does populate Text directly, we must
// not replace it with synthesized block content.
func TestSearchMessageFromSlack_PreservesNonEmptyText(t *testing.T) {
	msg := slackgo.SearchMessage{
		Text: "plain text body",
		Blocks: slackgo.Blocks{BlockSet: []slackgo.Block{
			slackgo.NewSectionBlock(
				slackgo.NewTextBlockObject("mrkdwn", "ignored", false, false),
				nil, nil,
			),
		}},
	}
	got := SearchMessageFromSlack(msg)
	if got.Text != "plain text body" {
		t.Fatalf("Text = %q, want original", got.Text)
	}
}

// TestSearchMessageFromSlack_SynthesizesFromSectionAndContext covers the
// shape slick itself sends: a section block holding the body and a
// context block holding the agent attribution.
func TestSearchMessageFromSlack_SynthesizesFromSectionAndContext(t *testing.T) {
	msg := slackgo.SearchMessage{
		Text: "",
		Blocks: slackgo.Blocks{BlockSet: []slackgo.Block{
			slackgo.NewSectionBlock(
				slackgo.NewTextBlockObject("mrkdwn", "Deploy complete", false, false),
				nil, nil,
			),
			slackgo.NewContextBlock("",
				slackgo.NewTextBlockObject("mrkdwn", ":robot_face: _Sent via slick_", false, false),
			),
		}},
	}
	got := SearchMessageFromSlack(msg)
	if !strings.Contains(got.Text, "Deploy complete") {
		t.Fatalf("Text = %q, want section body", got.Text)
	}
	if !strings.Contains(got.Text, "Sent via slick") {
		t.Fatalf("Text = %q, want context element", got.Text)
	}
}

// TestSearchMessageFromSlack_SynthesizesFromRichTextSection covers the
// shape Slack uses for human-typed messages via the composer.
func TestSearchMessageFromSlack_SynthesizesFromRichTextSection(t *testing.T) {
	msg := slackgo.SearchMessage{
		Text: "",
		Blocks: slackgo.Blocks{BlockSet: []slackgo.Block{
			&slackgo.RichTextBlock{
				Type: slackgo.MBTRichText,
				Elements: []slackgo.RichTextElement{
					&slackgo.RichTextSection{
						Type: slackgo.RTESection,
						Elements: []slackgo.RichTextSectionElement{
							&slackgo.RichTextSectionTextElement{Type: slackgo.RTSEText, Text: "Hello "},
							&slackgo.RichTextSectionUserElement{Type: slackgo.RTSEUser, UserID: "U123"},
							&slackgo.RichTextSectionTextElement{Type: slackgo.RTSEText, Text: " — check "},
							&slackgo.RichTextSectionLinkElement{Type: slackgo.RTSELink, URL: "https://example.com", Text: "the dashboard"},
							&slackgo.RichTextSectionTextElement{Type: slackgo.RTSEText, Text: " "},
							&slackgo.RichTextSectionEmojiElement{Type: slackgo.RTSEEmoji, Name: "rocket"},
						},
					},
				},
			},
		}},
	}
	got := SearchMessageFromSlack(msg)
	want := "Hello <@U123> — check the dashboard :rocket:"
	if got.Text != want {
		t.Fatalf("Text = %q, want %q", got.Text, want)
	}
}

// TestSearchMessageFromSlack_SynthesizesFromRichTextList covers the
// list variant — items render on separate lines with "- " prefixes.
func TestSearchMessageFromSlack_SynthesizesFromRichTextList(t *testing.T) {
	msg := slackgo.SearchMessage{
		Text: "",
		Blocks: slackgo.Blocks{BlockSet: []slackgo.Block{
			&slackgo.RichTextBlock{
				Type: slackgo.MBTRichText,
				Elements: []slackgo.RichTextElement{
					&slackgo.RichTextList{
						Type: slackgo.RTEList,
						Elements: []slackgo.RichTextElement{
							&slackgo.RichTextSection{
								Type: slackgo.RTESection,
								Elements: []slackgo.RichTextSectionElement{
									&slackgo.RichTextSectionTextElement{Type: slackgo.RTSEText, Text: "first"},
								},
							},
							&slackgo.RichTextSection{
								Type: slackgo.RTESection,
								Elements: []slackgo.RichTextSectionElement{
									&slackgo.RichTextSectionTextElement{Type: slackgo.RTSEText, Text: "second"},
								},
							},
						},
					},
				},
			},
		}},
	}
	got := SearchMessageFromSlack(msg)
	want := "- first\n- second"
	if got.Text != want {
		t.Fatalf("Text = %q, want %q", got.Text, want)
	}
}

// TestSearchMessageFromSlack_EmptyBlocksReturnsEmpty verifies that
// matches with no extractable text retain Text == "" (so callers can
// distinguish "no content recovered" from "content recovered").
func TestSearchMessageFromSlack_EmptyBlocksReturnsEmpty(t *testing.T) {
	msg := slackgo.SearchMessage{Text: "", Blocks: slackgo.Blocks{}}
	got := SearchMessageFromSlack(msg)
	if got.Text != "" {
		t.Fatalf("Text = %q, want empty", got.Text)
	}
}

func TestSearchMessageFromSlackPreservesNewRichTextReferences(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, element, want string }{
		{"file label", `{"type":"file","file_id":"F1","text":"Release notes","url":"https://example.com/file"}`, "Release notes"},
		{"file URL", `{"type":"file","file_id":"F1","url":"https://example.com/file"}`, "https://example.com/file"},
		{"file ID", `{"type":"file","file_id":"F1"}`, "[file F1]"},
		{"canvas label", `{"type":"canvas","file_id":"F2","label":"Runbook","text":"Other"}`, "Runbook"},
		{"canvas ID", `{"type":"canvas","file_id":"F2"}`, "[canvas F2]"},
		{"citation", `{"type":"citation","url":"https://example.com/source","text":"Source","index":1,"details":{"type":"web","url":"https://example.com/source"}}`, "Source"},
		{"message label", `{"type":"message_mention","channel_id":"C1","message_ts":"1746284582.123456","text":"Incident update"}`, "Incident update"},
		{"message ID", `{"type":"message_mention","channel_id":"C1","message_ts":"1746284582.123456"}`, "[message C1/1746284582.123456]"},
		{"canvas message", `{"type":"canvas_message_unfurl","root_message_channel":"C1","root_message_ts":"1746284582.123456"}`, "[message C1/1746284582.123456]"},
		{"canvas user", `{"type":"canvas_user_mention","user_id":"U1"}`, "<@U1>"},
		{"list item", `{"type":"list_record","file_id":"F3","record_id":"R1"}`, "[list F3/R1]"},
		{"workflow", `{"type":"workflow_mention","workflow_id":"W1","function_trigger_id":"T1","text":"Deploy"}`, "Deploy"},
		{"attachment", `{"type":"attachment_mention","url":"https://example.com/attachment","text":"Design"}`, "Design"},
		{"work object", `{"type":"work_object_mention","entity_id":"E1","app_id":"A1","text":"Ticket","url":"https://example.com/ticket"}`, "Ticket"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := `{"text":"","blocks":[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"See "},` + tc.element + `,{"type":"text","text":" today"}]}]}]}`
			var message slackgo.SearchMessage
			if err := json.Unmarshal([]byte(raw), &message); err != nil {
				t.Fatal(err)
			}
			got := SearchMessageFromSlack(message)
			if want := "See " + tc.want + " today"; got.Text != want {
				t.Fatalf("text = %q, want %q", got.Text, want)
			}
		})
	}
}

func TestSearchRecoversBodyBeforeAttribution(t *testing.T) {
	var message slackgo.SearchMessage
	err := json.Unmarshal([]byte(`{"blocks":[
		{"type":"section","fields":[{"type":"plain_text","text":"First"},{"type":"mrkdwn","text":"Second"}]},
		{"type":"table","rows":[[{"type":"raw_text","text":"Total"},{"type":"raw_number","value":0}],[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"link","url":"https://example.test","text":"details"}]}]}]]},
		{"type":"markdown","text":"Report"},
		{"type":"context","elements":[{"type":"mrkdwn","text":"Sent by test"}]}
	]}`), &message)
	if err != nil {
		t.Fatal(err)
	}
	if got := SearchMessageFromSlack(message).Text; got != "First\nSecond\nTotal\t0\ndetails\nReport\nSent by test" {
		t.Fatalf("search body = %q", got)
	}
}

func TestSearchMessageNativeContent(t *testing.T) {
	var msg slackgo.SearchMessage
	err := json.Unmarshal([]byte(`{"blocks":[
		{"type":"header","text":{"type":"plain_text","text":"Plan"}},
		{"type":"image","image_url":"https://example.org/chart.png","alt_text":"Latency chart"},
		{"type":"context","elements":[{"type":"image","image_url":"https://example.org/status.png","alt_text":"Green"}]},
		{"type":"rich_text","elements":[
			{"type":"rich_text_section","elements":[
				{"type":"text","text":"Run "},{"type":"text","text":"a_b","style":{"code":true}},
				{"type":"text","text":" with "},{"type":"usergroup","usergroup_id":"S123"},
				{"type":"text","text":" on "},{"type":"date","timestamp":0,"format":"{date}","fallback":"Thursday"},
				{"type":"text","text":" at "},{"type":"date","timestamp":60,"format":"{time}"},
				{"type":"emoji","name":"wave","skin_tone":3}
			]},
			{"type":"rich_text_list","style":"ordered","offset":2,"elements":[
				{"type":"rich_text_section","elements":[{"type":"text","text":"Build"}]},
				{"type":"rich_text_section","elements":[{"type":"text","text":"Deploy"}]}
			]},
			{"type":"rich_text_list","style":"bullet","indent":1,"elements":[
				{"type":"rich_text_section","elements":[{"type":"text","text":"Check"}]}
			]},
			{"type":"rich_text_quote","elements":[{"type":"text","text":"First\nSecond"}]},
			{"type":"rich_text_preformatted","elements":[{"type":"text","text":"curl "},{"type":"link","url":"https://example.org"}]}
		]}
	]}`), &msg)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Plan\nLatency chart\nGreen\nRun a_b with <!subteam^S123> on Thursday at 1970-01-01T00:01:00Z:wave::skin-tone-3:\n3. Build\n4. Deploy\n  - Check\n> First\n> Second\ncurl https://example.org"
	if got := SearchMessageFromSlack(msg).Text; got != want {
		t.Fatalf("Text = %q, want %q", got, want)
	}
}

func TestSearchMessageStaticBlocks(t *testing.T) {
	var msg slackgo.SearchMessage
	err := json.Unmarshal([]byte(`{"blocks":[
		{"type":"card","hero_image":{"type":"image","image_url":"https://example.org/a","alt_text":"Hero"}},
 {"type":"card","title":{"type":"plain_text","text":"Release"},"body":{"type":"mrkdwn","text":"Ready"}},
		{"type":"data_table","caption":"Builds","rows":[[{"type":"raw_text","text":"Passed"},{"type":"raw_number","value":12},{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"OK"}]}]}]]},
		{"type":"data_visualization","title":"Results","chart":{"type":"pie","segments":[{"label":"Passed","value":12}]}}
	]}`), &msg)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Hero\nRelease\nReady\nBuilds\nPassed\t12\tOK\nResults\nPassed: 12"
	if got := SearchMessageFromSlack(msg).Text; got != want {
		t.Fatalf("Text = %q, want %q", got, want)
	}
}
