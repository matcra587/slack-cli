package blockkit

import (
	"strings"
	"sync"
	"unicode/utf8"

	slackgo "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackutilsx"
	goldmark "github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

var defaultParser = sync.OnceValue(func() parser.Parser {
	return goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough)).Parser()
})

// FromMarkdown parses Markdown into Block Kit blocks. Literal user text is
// escaped with slackutilsx.EscapeMessage before inline formatting is translated
// to Slack mrkdwn. Explicit Markdown links generate Slack links with validated
// HTTP, HTTPS or mailto destinations; raw Slack mention/link sentinels remain
// escaped. Existing single-delimiter Slack formatting is preserved.
//
// Fenced code becomes literal rich text with an optional language.
// Unsupported block-level Markdown preserves readable escaped source. Raw
// --blocks JSON bypasses this conversion; its caller owns formatting/escaping.
func FromMarkdown(markdown string) ([]Block, error) {
	source := []byte(markdown)
	doc := defaultParser().Parse(text.NewReader(source))

	var blocks []Block
	var emptyFence bool
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Heading:
			title := strings.TrimSpace(strings.ReplaceAll(plainInline(n, source), "\n", " "))
			if title != "" && utf8.RuneCountInString(title) <= maxHeaderText {
				blocks = append(blocks, slackgo.NewHeaderBlock(PlainText(title)))
				continue
			}
			if title != "" {
				blocks = append(blocks, markdownFallback(n, source))
			}
		case *ast.Paragraph:
			if image, ok := node.FirstChild().(*ast.Image); ok && image.NextSibling() == nil {
				if block := markdownImage(image, source); block != nil {
					blocks = append(blocks, block)
					continue
				}
				blocks = append(blocks, markdownFallback(n, source))
				continue
			}
			content := strings.TrimSpace(markdownInline(node, source))
			if content != "" {
				blocks = append(blocks, slackgo.NewSectionBlock(MarkdownText(content), nil, nil))
			}
		case *ast.ThematicBreak:
			blocks = append(blocks, slackgo.NewDividerBlock())
		case *ast.List, *ast.Blockquote:
			if block := markdownContainer(node, source); block != nil {
				blocks = append(blocks, block)
				continue
			}
			if block := sourceFallback(node, source); block != nil {
				blocks = append(blocks, block)
			}
		case *ast.LinkReferenceDefinition:
			continue
		case *ast.FencedCodeBlock:
			code := fencedCodeBlock(n, source)
			if code == nil {
				emptyFence = true
				continue
			}
			blocks = append(blocks, code)
		case *extast.Table:
			table := tableFromNode(n, source)
			if len(table.Rows) > 0 {
				blocks = append(blocks, table)
			}
		default:
			if block := sourceFallback(node, source); block != nil {
				blocks = append(blocks, block)
			}
		}
	}

	if len(blocks) == 0 && emptyFence {
		content := slackutilsx.EscapeMessage(strings.TrimSpace(markdown))
		blocks = append(blocks, slackgo.NewSectionBlock(MarkdownText(content), nil, nil))
	}
	if err := ValidateBlocks(blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

func markdownFallback(node ast.Node, source []byte) Block {
	content := strings.TrimSpace(markdownInline(node, source))
	if utf8.RuneCountInString(content) > maxSectionText {
		literal := strings.TrimSpace(string(node.Lines().Value(source)))
		return slackgo.NewRichTextBlock("", slackgo.NewRichTextSection(slackgo.NewRichTextSectionTextElement(literal, nil)))
	}
	return slackgo.NewSectionBlock(MarkdownText(content), nil, nil)
}

func sourceFallback(node ast.Node, source []byte) Block {
	content := strings.TrimSpace(sourceFromNode(node, source))
	if content == "" {
		content = strings.TrimSpace(textFromNode(node, source))
	}
	if content == "" {
		return nil
	}
	return slackgo.NewSectionBlock(MarkdownText(slackutilsx.EscapeMessage(content)), nil, nil)
}

func fencedCodeBlock(node *ast.FencedCodeBlock, source []byte) *RichTextBlock {
	code := string(node.Lines().Value(source))
	code = strings.TrimSuffix(strings.ReplaceAll(code, "\r\n", "\n"), "\n")
	if strings.TrimSpace(code) == "" {
		return nil
	}
	pre := &slackgo.RichTextPreformatted{
		Type:     slackgo.RTEPreformatted,
		Elements: []slackgo.RichTextSectionElement{slackgo.NewRichTextSectionTextElement(code, nil)},
	}
	if node.Info != nil {
		for language := range strings.FieldsSeq(string(node.Info.Segment.Value(source))) {
			pre.Language = language
			break
		}
	}
	return slackgo.NewRichTextBlock("", pre)
}

func tableFromNode(table *extast.Table, source []byte) TableBlock {
	block := slackgo.NewTableBlock("")
	for i, alignment := range table.Alignments {
		if alignment == extast.AlignNone {
			continue
		}
		for len(block.ColumnSettings) <= i {
			block.ColumnSettings = append(block.ColumnSettings, slackgo.ColumnSetting{Align: slackgo.ColumnAlignmentLeft})
		}
		block.ColumnSettings[i].Align = slackgo.ColumnAlignment(alignment.String())
	}
	for node := table.FirstChild(); node != nil; node = node.NextSibling() {
		switch node.Kind() {
		case extast.KindTableHeader:
			if parsed := tableRowFromNode(node, source); len(parsed) > 0 {
				block.AddRow(parsed...)
			}
		case extast.KindTableRow:
			if parsed := tableRowFromNode(node, source); len(parsed) > 0 {
				block.AddRow(parsed...)
			}
		}
	}
	return *block
}

func tableRowFromNode(row ast.Node, source []byte) []slackgo.TableCell {
	var cells []slackgo.TableCell
	for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
		if cell.Kind() != extast.KindTableCell {
			continue
		}
		cells = append(cells, tableCell(cell, source))
	}
	return cells
}

func tableCell(cell ast.Node, source []byte) TableCell {
	elements := richInline(cell, source)
	if len(elements) == 0 {
		return RichTextCell("")
	}
	return slackgo.NewTableRichTextCell(slackgo.NewRichTextSection(elements...))
}

func sourceFromNode(node ast.Node, source []byte) string {
	if node == nil {
		return ""
	}
	start := minSegmentStart(node)
	if start < 0 || start >= len(source) {
		return ""
	}

	start = lineStart(start, source)
	stop := min(segmentLineEnd(maxSegmentStop(node), source), len(source))
	if stop <= start {
		return ""
	}
	return string(source[start:stop])
}

func lineStart(pos int, source []byte) int {
	if pos > len(source) {
		pos = len(source)
	}
	for pos > 0 && source[pos-1] != '\n' {
		pos--
	}
	return pos
}

func minSegmentStart(node ast.Node) int {
	min := -1
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() != ast.TypeBlock || n.Lines() == nil {
			return ast.WalkContinue, nil
		}
		for i := range n.Lines().Len() {
			segment := n.Lines().At(i)
			if segment.Start >= 0 && (min == -1 || segment.Start < min) {
				min = segment.Start
			}
		}
		return ast.WalkContinue, nil
	})
	return min
}

func maxSegmentStop(node ast.Node) int {
	max := -1
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() != ast.TypeBlock || n.Lines() == nil {
			return ast.WalkContinue, nil
		}
		for i := range n.Lines().Len() {
			segment := n.Lines().At(i)
			if segment.Stop > max {
				max = segment.Stop
			}
		}
		return ast.WalkContinue, nil
	})
	return max
}

func segmentLineEnd(stop int, source []byte) int {
	if stop > 0 && stop <= len(source) && source[stop-1] == '\n' {
		return stop
	}
	return extendLineStop(stop, source)
}

func extendLineStop(stop int, source []byte) int {
	for stop < len(source) && source[stop] != '\n' {
		stop++
	}
	if stop < len(source) && source[stop] == '\n' {
		stop++
	}
	return stop
}

func textFromNode(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		writeLeaf(&b, n, source)
		return ast.WalkContinue, nil
	})
	return b.String()
}

func writeLeaf(b *strings.Builder, node ast.Node, source []byte) {
	switch typed := node.(type) {
	case *ast.Text:
		b.Write(typed.Segment.Value(source))
		if typed.SoftLineBreak() || typed.HardLineBreak() {
			b.WriteByte('\n')
		}
	case *ast.String:
		b.Write(typed.Value)
	case *ast.AutoLink:
		b.Write(typed.Label(source))
	case *ast.RawHTML:
		b.Write(typed.Segments.Value(source))
	}
}
