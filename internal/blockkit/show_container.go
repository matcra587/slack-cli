package blockkit

import (
	"errors"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func newContainer(content, title string) (Block, error) {
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("--display container requires a nonblank --title")
	}
	rows, err := parseRecords(content, 0)
	if err != nil {
		return nil, err
	}
	sections, err := displaySections(rows[0], ": ")
	if err != nil {
		return nil, err
	}
	b := slackgo.NewContainerBlock(sections...).WithTitle(PlainText(title)).WithCollapsible(true, true)
	if err := validateContainer(*b); err != nil {
		return nil, err
	}
	return b, nil
}

func validateContainer(b slackgo.ContainerBlock) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if b.Title == nil || strings.TrimSpace(b.Title.Text) == "" || b.Title.Verbatim || b.RichTextTitle != nil {
		return errors.New("container requires a nonblank plain text title")
	}
	if b.Subtitle != nil || b.Icon != nil {
		return errors.New("container does not support subtitles or icons")
	}
	for i, child := range b.ChildBlocks.BlockSet {
		if err := validateDisplaySection(i, child); err != nil {
			return err
		}
	}
	return nil
}

func containerPlain(b slackgo.ContainerBlock) string {
	if b.Title == nil {
		return ""
	}
	lines := []string{b.Title.Text}
	for _, child := range b.ChildBlocks.BlockSet {
		if section, ok := child.(*SectionBlock); ok && section != nil && section.Text != nil {
			lines = append(lines, section.Text.Text)
		}
	}

	return strings.Join(lines, "\n")
}
