package blockkit

import (
	slackgo "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackutilsx"
)

func AttributionBlock(emoji, label string) *ContextBlock {
	return AttributionBlockWithMessage(emoji, "Sent via slack-cli ("+label+")")
}

func AttributionBlockWithMessage(emoji, message string) *ContextBlock {
	return slackgo.NewContextBlock("", MarkdownText(slackutilsx.EscapeMessage(emoji+" _"+message+"_")))
}
