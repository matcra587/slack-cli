package blockkit

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	slackgo "github.com/slack-go/slack"
)

const editIDPrefix = "slick_edit_"

// WithEditTime adds a visible timestamp because chat.update hides Slack's
// edited label for messages with blocks. Attribution shares the same row.
func WithEditTime(blocks []Block, now time.Time, attribution *ContextBlock) ([]Block, error) {
	if len(blocks) == 0 {
		return blocks, nil
	}
	blocks = slices.DeleteFunc(blocks, isEditContext)
	if len(blocks) >= maxBlocks {
		return nil, fmt.Errorf("edits allow up to %d content blocks plus one block for the edit time", maxBlocks-1)
	}
	footer := attribution
	if footer == nil {
		footer = slackgo.NewContextBlock("")
	}
	footer.BlockID = editIDPrefix + strconv.FormatInt(now.UnixNano(), 10)
	footer.ContextElements.Elements = append(footer.ContextElements.Elements, MarkdownText(editTime(now)))
	blocks = append(blocks, footer)
	return blocks, ValidateBlocks(blocks)
}

func editTime(at time.Time) string {
	return fmt.Sprintf("Edited <!date^%d^{date_short} at {time}|%s UTC>", at.Unix(), at.UTC().Format("2006-01-02 15:04"))
}

func isEditContext(block Block) bool {
	context, ok := block.(*ContextBlock)
	if !ok || !strings.HasPrefix(context.BlockID, editIDPrefix) {
		return false
	}
	nanos, err := strconv.ParseInt(strings.TrimPrefix(context.BlockID, editIDPrefix), 10, 64)
	elements := context.ContextElements.Elements
	if err != nil || len(elements) < 1 || len(elements) > 2 {
		return false
	}
	stamp, ok := elements[len(elements)-1].(*TextObject)
	return ok && stamp.Type == TextTypeMarkdown && stamp.Text == editTime(time.Unix(0, nanos))
}
