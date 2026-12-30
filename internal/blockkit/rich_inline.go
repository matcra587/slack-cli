package blockkit

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	slackgo "github.com/slack-go/slack"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
)

var emojiName = regexp.MustCompile(`:[a-z0-9_+\-]+:`)

func richInline(node ast.Node, source []byte) []slackgo.RichTextSectionElement {
	return appendRichInline(nil, node, source, slackgo.RichTextSectionTextStyle{})
}

func appendRichInline(elements []slackgo.RichTextSectionElement, node ast.Node, source []byte, style slackgo.RichTextSectionTextStyle) []slackgo.RichTextSectionElement {
	var formatting *slackgo.RichTextSectionTextStyle
	if style != (slackgo.RichTextSectionTextStyle{}) {
		formatting = &style
	}
	var pending strings.Builder
	flush := func() {
		if pending.Len() != 0 {
			elements = append(elements, slackgo.NewRichTextSectionTextElement(pending.String(), formatting))
			pending.Reset()
		}
	}
	addText := func(value string) { pending.WriteString(value) }
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *ast.Text:
			value := string(n.Segment.Value(source))
			start := 0
			for _, match := range emojiName.FindAllStringIndex(value, -1) {
				before, _ := utf8.DecodeLastRuneInString(value[:match[0]])
				after, _ := utf8.DecodeRuneInString(value[match[1]:])
				if before == '\\' || unicode.IsLetter(before) || unicode.IsDigit(before) || unicode.IsLetter(after) || unicode.IsDigit(after) {
					continue
				}
				addText(decodeInline(value[start:match[0]]))
				flush()
				elements = append(elements, slackgo.NewRichTextSectionEmojiElement(value[match[0]+1:match[1]-1], 0, formatting))
				start = match[1]
			}
			addText(decodeInline(value[start:]))
			if n.SoftLineBreak() || n.HardLineBreak() {
				addText("\n")
			}
		case *ast.String:
			addText(string(n.Value))
		case *ast.RawHTML:
			addText(string(n.Segments.Value(source)))
		case *ast.Emphasis:
			flush()
			next := style
			if n.Level == 2 || n.Pos() >= 0 && n.Pos() < len(source) && source[n.Pos()] == '*' {
				next.Bold = true
			} else {
				next.Italic = true
			}
			elements = appendRichInline(elements, n, source, next)
		case *extast.Strikethrough:
			flush()
			next := style
			next.Strike = true
			elements = appendRichInline(elements, n, source, next)
		case *ast.CodeSpan:
			flush()
			next := style
			next.Code = true
			elements = append(elements, slackgo.NewRichTextSectionTextElement(textFromNode(n, source), &next))
		case *ast.Link:
			label := plainInline(n, source)
			dest := decodeInline(string(n.Destination))
			if target := linkTarget(dest); target != "" {
				flush()
				elements = append(elements, slackgo.NewRichTextSectionLinkElement(target, label, formatting))
			} else {
				addText("[" + label + "](" + dest + ")")
			}
		case *ast.AutoLink:
			label := string(n.Label(source))
			if target := linkTarget(string(n.URL(source))); target != "" {
				flush()
				elements = append(elements, slackgo.NewRichTextSectionLinkElement(target, label, formatting))
			} else {
				addText(label)
			}
		case *ast.Image:
			addText("![" + plainInline(n, source) + "](" + decodeInline(string(n.Destination)) + ")")
		default:
			addText(textFromNode(n, source))
		}
	}
	flush()
	return elements
}

func decodeInline(value string) string {
	return html.UnescapeString(string(util.UnescapePunctuations([]byte(value))))
}

func plainInline(node ast.Node, source []byte) string {
	return richTextSectionElementsToString(richInline(node, source))
}
