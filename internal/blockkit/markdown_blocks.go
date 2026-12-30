package blockkit

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	slackgo "github.com/slack-go/slack"
	"github.com/yuin/goldmark/ast"
)

// Require a DNS-style hostname with an alphabetic suffix. No DNS lookups.
var imageHost = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func validImageTarget(target string) bool {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !imageHost.MatchString(u.Hostname()) {
		return false
	}
	switch suffix := strings.ToLower(u.Hostname()[strings.LastIndexByte(u.Hostname(), '.')+1:]); suffix {
	case "localhost", "local", "internal", "lan", "home", "invalid":
		return false
	}
	return true
}

func markdownImage(image *ast.Image, source []byte) *slackgo.ImageBlock {
	alt := strings.TrimSpace(plainInline(image, source))
	target := linkTarget(decodeInline(string(image.Destination)))
	if !validImageTarget(target) {
		return nil
	}
	if alt == "" || utf8.RuneCountInString(alt) > 2000 || utf8.RuneCountInString(target) > 3000 {
		return nil
	}
	return slackgo.NewImageBlock(target, alt, "", nil)
}

func markdownContainer(node ast.Node, source []byte) *RichTextBlock {
	if list, ok := node.(*ast.List); ok {
		elements := markdownList(list, source, 0)
		if len(elements) == 0 {
			return nil
		}
		return slackgo.NewRichTextBlock("", elements...)
	}
	var elements []slackgo.RichTextSectionElement
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if child.Kind() != ast.KindParagraph {
			return nil
		}
		if len(elements) > 0 {
			elements = append(elements, slackgo.NewRichTextSectionTextElement("\n\n", nil))
		}
		elements = append(elements, richInline(child, source)...)
	}
	if len(elements) == 0 {
		return nil
	}
	return slackgo.NewRichTextBlock("", &slackgo.RichTextQuote{Type: slackgo.RTEQuote, Elements: elements})
}

func markdownList(list *ast.List, source []byte, indent int) []slackgo.RichTextElement {
	style := slackgo.RTEListBullet
	offset := 0
	if list.IsOrdered() {
		style = slackgo.RTEListOrdered
		if list.Start < 1 {
			return nil
		}
		offset = list.Start - 1
	}
	var result []slackgo.RichTextElement
	var group *slackgo.RichTextList
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		content := item.FirstChild()
		if content == nil || (content.Kind() != ast.KindParagraph && content.Kind() != ast.KindTextBlock) {
			return nil
		}
		elements := richInline(content, source)
		if len(elements) == 0 {
			return nil
		}
		if group == nil {
			group = slackgo.NewRichTextList(style, indent)
			group.Offset = offset
			result = append(result, group)
		}
		group.Elements = append(group.Elements, slackgo.NewRichTextSection(elements...))
		if list.IsOrdered() {
			offset++
		}
		for child := content.NextSibling(); child != nil; child = child.NextSibling() {
			nested, ok := child.(*ast.List)
			if !ok {
				return nil
			}
			children := markdownList(nested, source, indent+1)
			if len(children) == 0 {
				return nil
			}
			result = append(result, children...)
			group = nil
		}
	}
	return result
}
