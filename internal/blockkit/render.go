package blockkit

import (
	"cmp"
	"strconv"
	"strings"
	"sync"
	"time"

	slackgo "github.com/slack-go/slack"
)

var defaultStripReplacer = sync.OnceValue(func() *strings.Replacer {
	return strings.NewReplacer("*", "", "_", "", "`", "")
})

func RenderMarkdown(blocks []Block) string {
	return renderBlocks(blocks, false)
}

func RenderPlain(blocks []Block) string {
	return renderBlocks(blocks, true)
}

func renderBlocks(blocks []Block, plain bool) string {
	var b strings.Builder
	writeText := func(text string) {
		if plain {
			text = stripMarkdown(text)
		}
		writeLine(&b, text)
	}
	for _, block := range blocks {
		switch typed := elementValue(block).(type) {
		case HeaderBlock:
			if typed.Text != nil && typed.Text.Text != "" {
				title := typed.Text.Text
				if !plain {
					title = "# " + title
				}
				writeLine(&b, title)
			}
		case DividerBlock:
			writeLine(&b, "---")
		case ImageBlock:
			alt := typed.AltText
			if !plain && typed.ImageURL != "" {
				alt = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(alt)
				alt = "![" + alt + "](" + typed.ImageURL + ")"
			}
			writeLine(&b, alt)
		case SectionBlock:
			if typed.Text != nil {
				writeText(typed.Text.Text)
			}
		case ContextBlock:
			for _, element := range typed.ContextElements.Elements {
				if text, ok := element.(*TextObject); ok {
					writeText(text.Text)
				}
			}
		case slackgo.CardBlock, slackgo.DataTableBlock, slackgo.DataVisualizationBlock, slackgo.ContainerBlock, slackgo.LayoutBlock, slackgo.CarouselBlock, slackgo.TaskCardBlock, slackgo.PlanBlock, planBlock:
			writeLine(&b, StaticBlockText(block))
		case TableBlock:
			renderTable(writeText, &typed)
		case RichTextBlock:
			for _, element := range typed.Elements {
				text := richTextElementToString(element)
				if pre, ok := element.(*slackgo.RichTextPreformatted); ok && !plain {
					fence := codeFence(text)
					text = fence + pre.Language + "\n" + text + "\n" + fence
				}
				writeLine(&b, text)
			}
		}
	}
	return b.String()
}

func codeFence(code string) string {
	width := 3
	for line := range strings.Lines(code) {
		line = strings.TrimLeft(line, " \t")
		width = max(width, len(line)-len(strings.TrimLeft(line, "`"))+1)
	}
	return strings.Repeat("`", width)
}

func renderTable(writeText func(string), table *TableBlock) {
	for _, row := range table.Rows {
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, tableCellPlain(cell))
		}
		writeText(strings.Join(cells, "\t"))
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
		return "> " + strings.ReplaceAll(body, "\n", "\n> ")
	case *slackgo.RichTextPreformatted:
		return richTextSectionElementsToString(e.Elements)
	case *slackgo.RichTextList:
		var items []string
		indent := strings.Repeat("  ", min(max(e.Indent, 0), 64))
		for _, item := range e.Elements {
			if text := richTextElementToString(item); text != "" {
				marker := "- "
				if e.Style == slackgo.RTEListOrdered {
					marker = strconv.Itoa(max(e.Offset, 0)+len(items)+1) + ". "
				}
				prefix := indent + marker
				items = append(items, prefix+strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", len(prefix))))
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
		case *slackgo.RichTextSectionTagElement:
			b.WriteString(e.Text)
		case slackgo.RichTextSectionTagElement:
			b.WriteString(e.Text)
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
			if e.SkinTone >= 2 && e.SkinTone <= 6 {
				b.WriteString(":skin-tone-" + strconv.Itoa(e.SkinTone) + ":")
			}
		case *slackgo.RichTextSectionDateElement:
			if e.Fallback != nil && *e.Fallback != "" {
				b.WriteString(*e.Fallback)
			} else {
				b.WriteString(time.Unix(int64(e.Timestamp), 0).UTC().Format(time.RFC3339))
			}
		case *slackgo.RichTextSectionUserGroupElement:
			b.WriteString("<!subteam^" + e.UsergroupID + ">")
		case *slackgo.RichTextSectionTeamElement:
			b.WriteString("[team " + e.TeamID + "]")
		case *slackgo.RichTextSectionColorElement:
			b.WriteString(e.Value)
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

func dataTablePlain(table *slackgo.DataTableBlock) string {
	var b strings.Builder
	writeLine(&b, table.Caption)
	for _, row := range table.Rows {
		cells := make([]string, 0, len(row))
		for _, cell := range row {
			cells = append(cells, tableCellPlain(cell))
		}
		writeLine(&b, strings.Join(cells, "\t"))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func tableCellPlain(cell any) string {
	switch typed := elementValue(cell).(type) {
	case slackgo.DataTableRawTextCell:
		return typed.Text
	case slackgo.DataTableRawNumberCell:
		return cmp.Or(typed.Text, strconv.FormatFloat(typed.Value, 'f', -1, 64))
	case slackgo.DataTableRichTextCell:
		return RichTextPlain(&RichTextBlock{Elements: typed.Elements})
	case slackgo.TableRichTextCell:
		return RichTextPlain(&RichTextBlock{Elements: typed.Elements})
	case slackgo.TableRawTextCell:
		return typed.Text
	case slackgo.TableRawNumberCell:
		return cmp.Or(typed.Text, strconv.FormatFloat(typed.Value, 'f', -1, 64))
	}
	return ""
}

func StaticBlockText(block Block) string {
	var b strings.Builder
	switch v := elementValue(block).(type) {
	case slackgo.ContainerBlock:
		return containerPlain(v)
	case slackgo.LayoutBlock:
		return layoutPlain(v)
	case slackgo.CarouselBlock:
		return carouselPlain(v)
	case slackgo.TaskCardBlock:
		return taskPlain(v)
	case slackgo.PlanBlock:
		return planPlain(v)
	case planBlock:
		return planPlain(v.PlanBlock)
	case slackgo.CardBlock:
		if v.HeroImage != nil {
			writeLine(&b, v.HeroImage.AltText)
		}
		for _, f := range []*slackgo.TextBlockObject{v.Title, v.Subtitle, v.Body, v.Subtext} {
			if f != nil {
				writeLine(&b, f.Text)
			}
		}
	case slackgo.DataTableBlock:
		return dataTablePlain(&v)
	case slackgo.DataVisualizationBlock:
		writeLine(&b, v.Title)
		var series []slackgo.DataVisualizationDataSeries
		switch chart := elementValue(v.Chart).(type) {
		case slackgo.DataVisualizationPieChart:
			for _, p := range chart.Segments {
				writeLine(&b, p.Label+": "+strconv.FormatFloat(p.Value, 'f', -1, 64))
			}
		case slackgo.DataVisualizationBarChart:
			series = chart.Series
		case slackgo.DataVisualizationLineChart:
			series = chart.Series
		case slackgo.DataVisualizationAreaChart:
			series = chart.Series
		}
		for _, group := range series {
			writeLine(&b, group.Name)
			for _, p := range group.Data {
				writeLine(&b, p.Label+": "+strconv.FormatFloat(p.Value, 'f', -1, 64))
			}
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}
