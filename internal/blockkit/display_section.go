package blockkit

import (
	"errors"
	"fmt"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func displaySections(record dataRecord, separator string) ([]Block, error) {
	sections := make([]Block, 0, len(record.keys))
	for i, key := range record.keys {
		value, ok := record.fields[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("field %d must be a nonblank string", i+1)
		}
		sections = append(sections, slackgo.NewSectionBlock(PlainText(key+separator+value), nil, nil))
	}
	return sections, nil
}

func validateDisplaySection(index int, child Block) error {
	section, ok := child.(*SectionBlock)
	if !ok || section == nil || section.Type != slackgo.MBTSection {
		return errors.New("expected a section block")
	}
	if section.Accessory != nil || len(section.Fields) != 0 {
		return errors.New("section cannot contain accessories or fields")
	}
	text := section.Text
	if text == nil || text.Type != TextTypePlain || text.Verbatim || strings.TrimSpace(text.Text) == "" {
		return errors.New("section requires nonblank plain text")
	}
	return validateSectionBlock(index, section)
}
