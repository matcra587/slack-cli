package blockkit

import (
	"html"
	"strings"
	"sync"

	slackgo "github.com/slack-go/slack"
	"github.com/slack-go/slack/slackutilsx"
	goldmark "github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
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
// Unsupported block-level Markdown preserves readable escaped source. Raw
// --blocks JSON bypasses this conversion; its caller owns formatting/escaping.
func FromMarkdown(markdown string) ([]Block, error) {
	source := []byte(markdown)
	doc := defaultParser().Parse(text.NewReader(source))

	var blocks []Block
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		switch node.Kind() {
		case ast.KindParagraph:
			content := strings.TrimSpace(markdownInline(node, source))
			if content != "" {
				blocks = append(blocks, slackgo.NewSectionBlock(MarkdownText(content), nil, nil))
			}
		case ast.KindHeading:
			content := strings.TrimSpace(markdownInline(node, source))
			if content != "" {
				blocks = append(blocks, slackgo.NewSectionBlock(MarkdownText(content), nil, nil))
			}
		case ast.KindLinkReferenceDefinition:
			continue
		case extast.KindTable:
			table := tableFromNode(node, source)
			if len(table.Rows) > 0 {
				blocks = append(blocks, table)
			}
		default:
			content := strings.TrimSpace(sourceFromNode(node, source))
			if content == "" {
				content = strings.TrimSpace(textFromNode(node, source))
			}
			if content != "" {
				blocks = append(blocks, slackgo.NewSectionBlock(MarkdownText(slackutilsx.EscapeMessage(content)), nil, nil))
			}
		}
	}

	if err := ValidateBlocks(blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

func tableFromNode(table ast.Node, source []byte) TableBlock {
	block := slackgo.NewTableBlock("")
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
	var elements []slackgo.RichTextSectionElement
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			elements = append(elements, slackgo.NewRichTextSectionTextElement(plain.String(), nil))
			plain.Reset()
		}
	}
	_ = ast.Walk(cell, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			label := textFromNode(node, source)
			dest := html.UnescapeString(string(util.UnescapePunctuations(node.Destination)))
			if target := linkTarget(dest); target != "" {
				flush()
				elements = append(elements, slackgo.NewRichTextSectionLinkElement(target, label, nil))
			} else {
				plain.WriteString("[" + label + "](" + dest + ")")
			}
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			label := string(node.Label(source))
			if target := linkTarget(string(node.URL(source))); target != "" {
				flush()
				elements = append(elements, slackgo.NewRichTextSectionLinkElement(target, label, nil))
			} else {
				plain.WriteString(label)
			}
		default:
			writeLeaf(&plain, n, source)
		}
		return ast.WalkContinue, nil
	})
	flush()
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

	stop := maxSegmentStop(node)
	if fenced, ok := node.(*ast.FencedCodeBlock); ok {
		if fenced.Info != nil && fenced.Info.Segment.Start >= 0 {
			start = lineStart(fenced.Info.Segment.Start, source)
		} else {
			start = previousLineStart(lineStart(start, source), source)
		}
		stop = fencedCodeStop(stop, source)
	} else {
		start = lineStart(start, source)
		stop = segmentLineEnd(stop, source)
	}
	if stop > len(source) {
		stop = len(source)
	}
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

func previousLineStart(pos int, source []byte) int {
	if pos <= 0 {
		return 0
	}
	pos--
	for pos > 0 && source[pos-1] != '\n' {
		pos--
	}
	return pos
}

func fencedCodeStop(stop int, source []byte) int {
	stop = segmentLineEnd(stop, source)
	if stop >= len(source) {
		return stop
	}
	lineEnd := extendLineStop(stop, source)
	line := strings.TrimSpace(string(source[stop:lineEnd]))
	if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
		return lineEnd
	}
	return stop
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
