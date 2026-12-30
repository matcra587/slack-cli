package blockkit

import (
	"errors"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func newLayout(content, title string) (Block, error) {
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("--display layout requires a nonblank --title")
	}
	rows, err := parseRecords(content, 5)
	if err != nil {
		return nil, err
	}
	b := slackgo.NewLayoutBlock(title).WithLabelVisible(true).WithGridLines(slackgo.LayoutGridLinesRows)
	fallback := []Block{slackgo.NewSectionBlock(PlainText(title), nil, nil)}
	for _, record := range rows {
		sections, err := displaySections(record, ": ")
		if err != nil {
			return nil, err
		}
		fallback = append(fallback, sections...)
		row := slackgo.NewLayoutRow()
		for i, cell := range sections {
			key := record.keys[i]
			value, _ := record.fields[key].(string)
			if strings.Contains(value, "\n") {
				cell = layoutList(key, value)
			}
			row.AddItem(slackgo.NewLayoutItem(cell))
		}
		b.AddRow(row)
	}
	b.WithFallback(fallback...)
	if err := validateLayout(*b); err != nil {
		return nil, err
	}
	return b, nil
}

// Slack can flatten line breaks in plain text layout cells.
func layoutList(label, value string) *RichTextBlock {
	heading := slackgo.NewRichTextSectionTextElement(label, &slackgo.RichTextSectionTextStyle{Bold: true})
	list := slackgo.NewRichTextList(slackgo.RTEListBullet, 0)
	for line := range strings.Lines(value) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		text := slackgo.NewRichTextSectionTextElement(line, nil)
		list.Elements = append(list.Elements, slackgo.NewRichTextSection(text))
	}
	return slackgo.NewRichTextBlock("", slackgo.NewRichTextSection(heading), list)
}

func validateLayout(b slackgo.LayoutBlock) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(b.Label) == "" {
		return errors.New("layout requires a nonblank label")
	}
	if b.Fallback != nil {
		if len(b.Fallback.BlockSet) > maxBlocks {
			return errors.New("too many layout fallback blocks")
		}
		for i, child := range b.Fallback.BlockSet {
			if err := validateDisplaySection(i, child); err != nil {
				return err
			}
		}
	}
	for _, row := range b.Rows {
		for i, item := range row.Items {
			if rich, ok := item.Block.(*RichTextBlock); ok {
				if len(rich.Elements) == 0 || strings.TrimSpace(RichTextPlain(rich)) == "" {
					return errors.New("layout rich text must not be empty")
				}
				if err := validateRichTextElements(i, rich.Elements); err != nil {
					return err
				}
				continue
			}
			if err := validateDisplaySection(i, item.Block); err != nil {
				return err
			}
		}
	}
	return nil
}

func layoutPlain(b slackgo.LayoutBlock) string {
	lines := []string{b.Label}
	for _, row := range b.Rows {
		if row == nil {
			continue
		}
		var cells []string
		separator := " | "
		for _, item := range row.Items {
			if item == nil {
				continue
			}
			switch child := item.Block.(type) {
			case *SectionBlock:
				if child != nil && child.Text != nil {
					cells = append(cells, child.Text.Text)
				}
			case *RichTextBlock:
				if child != nil {
					cells = append(cells, RichTextPlain(child))
					separator = "\n"
				}
			}
		}
		lines = append(lines, strings.Join(cells, separator))
	}
	return strings.Join(lines, "\n")
}
