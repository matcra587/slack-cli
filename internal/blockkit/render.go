package blockkit

import (
	"cmp"
	"strconv"
	"strings"
	"sync"

	slackgo "github.com/slack-go/slack"
)

var defaultStripReplacer = sync.OnceValue(func() *strings.Replacer {
	return strings.NewReplacer("*", "", "_", "", "`", "")
})

func RenderMarkdown(blocks []Block) string {
	var b strings.Builder
	for _, block := range blocks {
		switch typed := block.(type) {
		case *SectionBlock:
			if typed.Text != nil {
				writeLine(&b, typed.Text.Text)
			}
		case SectionBlock:
			if typed.Text != nil {
				writeLine(&b, typed.Text.Text)
			}
		case *ContextBlock:
			for _, element := range typed.ContextElements.Elements {
				if text, ok := element.(*TextObject); ok {
					writeLine(&b, text.Text)
				}
			}
		case ContextBlock:
			for _, element := range typed.ContextElements.Elements {
				if text, ok := element.(*TextObject); ok {
					writeLine(&b, text.Text)
				}
			}
		case *TableBlock:
			renderTable(&b, typed)
		case TableBlock:
			renderTable(&b, &typed)
		}
	}
	return b.String()
}

func RenderPlain(blocks []Block) string {
	return stripMarkdown(RenderMarkdown(blocks))
}

func renderTable(b *strings.Builder, table *TableBlock) {
	for _, row := range table.Rows {
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, tableCellPlain(cell))
		}
		writeLine(b, strings.Join(cells, "\t"))
	}
}

func RichTextPlain(block *slackgo.RichTextBlock) string {
	var parts []string
	for _, el := range block.Elements {
		if text := richTextElementToString(el); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func richTextElementToString(el slackgo.RichTextElement) string {
	switch e := el.(type) {
	case *slackgo.RichTextSection:
		return richTextSectionElementsToString(e.Elements)
	case *slackgo.RichTextQuote:
		body := richTextSectionElementsToString(e.Elements)
		if body == "" {
			return ""
		}
		return "> " + body
	case *slackgo.RichTextPreformatted:
		return richTextSectionElementsToString(e.Elements)
	case *slackgo.RichTextList:
		var items []string
		for _, item := range e.Elements {
			if text := richTextElementToString(item); text != "" {
				items = append(items, "- "+text)
			}
		}
		return strings.Join(items, "\n")
	}
	return ""
}

func richTextSectionElementsToString(elems []slackgo.RichTextSectionElement) string {
	var b strings.Builder
	for _, el := range elems {
		switch e := el.(type) {
		case *slackgo.RichTextSectionTextElement:
			b.WriteString(e.Text)
		case *slackgo.RichTextSectionLinkElement:
			if e.Text != "" {
				b.WriteString(e.Text)
			} else {
				b.WriteString(e.URL)
			}
		case *slackgo.RichTextSectionEmojiElement:
			b.WriteString(":" + e.Name + ":")
		case *slackgo.RichTextSectionUserElement:
			b.WriteString("<@" + e.UserID + ">")
		case *slackgo.RichTextSectionChannelElement:
			b.WriteString("<#" + e.ChannelID + ">")
		case *slackgo.RichTextSectionBroadcastElement:
			b.WriteString("<!" + e.Range + ">")
		case *slackgo.RichTextSectionFileElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[file "+e.FileID+"]"))
			}
		case *slackgo.RichTextSectionCanvasElement:
			if e != nil {
				label := ""
				if e.Label != nil {
					label = *e.Label
				}
				b.WriteString(cmp.Or(label, e.Text, e.URL, "[canvas "+e.FileID+"]"))
			}
		case *slackgo.RichTextSectionCitationElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[citation]"))
			}
		case *slackgo.RichTextSectionMessageMentionElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[message "+e.ChannelID+"/"+e.MessageTimestamp+"]"))
			}
		case *slackgo.RichTextSectionCanvasMessageUnfurlElement:
			if e != nil {
				b.WriteString("[message " + e.RootMessageChannel + "/" + e.RootMessageTimestamp + "]")
			}
		case *slackgo.RichTextSectionCanvasUserMentionElement:
			if e != nil {
				b.WriteString("<@" + e.UserID + ">")
			}
		case *slackgo.RichTextSectionListRecordElement:
			if e != nil {
				ref := e.FileID
				if e.RecordID != "" {
					ref += "/" + e.RecordID
				}
				b.WriteString(cmp.Or(e.Text, e.URL, "[list "+ref+"]"))
			}
		case *slackgo.RichTextSectionWorkflowMentionElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[workflow "+e.WorkflowID+"]"))
			}
		case *slackgo.RichTextSectionAttachmentMentionElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[attachment "+e.EntityID+"]"))
			}
		case *slackgo.RichTextSectionWorkObjectMentionElement:
			if e != nil {
				b.WriteString(cmp.Or(e.Text, e.URL, "[work object "+e.EntityID+"]"))
			}
		}
	}
	return b.String()
}

func writeLine(b *strings.Builder, line string) {
	if line == "" {
		return
	}
	b.WriteString(line)
	b.WriteByte('\n')
}

func stripMarkdown(s string) string {
	return defaultStripReplacer().Replace(s)
}

func tableCellPlain(cell TableCell) string {
	switch typed := cell.(type) {
	case *slackgo.TableRichTextCell:
		if typed != nil {
			return RichTextPlain(&RichTextBlock{Elements: typed.Elements})
		}
	case slackgo.TableRichTextCell:
		return tableCellPlain(&typed)
	case *slackgo.TableRawTextCell:
		if typed != nil {
			return typed.Text
		}
	case slackgo.TableRawTextCell:
		return typed.Text
	case *slackgo.TableRawNumberCell:
		if typed != nil {
			if typed.Text != "" {
				return typed.Text
			}
			return strconv.FormatFloat(typed.Value, 'f', -1, 64)
		}
	case slackgo.TableRawNumberCell:
		return tableCellPlain(&typed)
	}
	return ""
}
