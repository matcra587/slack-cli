package blockkit

import (
	"errors"
	"fmt"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func newCarousel(content, title string) (Block, error) {
	if title != "" {
		return nil, errors.New("carousel accepts titles only inside individual cards")
	}
	rows, err := parseRecords(content, 10)
	if err != nil {
		return nil, err
	}
	carousel := slackgo.NewCarouselBlock()
	for i, row := range rows {
		card, err := cardFromRecord(row, "")
		if err != nil {
			return nil, fmt.Errorf("carousel card %d: %w", i+1, err)
		}
		carousel.AddCard(card)
	}
	if err := validateCarousel(*carousel); err != nil {
		return nil, err
	}
	return carousel, nil
}

func validateCarousel(b slackgo.CarouselBlock) error {
	if len(b.Elements) < 1 || len(b.Elements) > 10 {
		return errors.New("carousel requires 1 to 10 cards")
	}
	for i, card := range b.Elements {
		if card == nil || card.Type != slackgo.MBTCard {
			return fmt.Errorf("carousel element %d must be a card", i+1)
		}
		if err := validateBlockID(i+1, card.BlockID); err != nil {
			return err
		}
		if err := validateCard(i+1, *card); err != nil {
			return err
		}
		for _, img := range []*slackgo.ImageBlockElement{card.HeroImage, card.Icon} {
			if img != nil && img.ImageURL != nil && (!validImageTarget(*img.ImageURL) || linkTarget(*img.ImageURL) == "") {
				return fmt.Errorf("carousel card %d requires a public HTTPS image URL", i+1)
			}
		}
	}
	return nil
}

func carouselPlain(b slackgo.CarouselBlock) string {
	var lines []string
	for _, card := range b.Elements {
		if card != nil {
			lines = append(lines, StaticBlockText(card))
		}
	}
	return strings.Join(lines, "\n")
}
