package blockkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	slackgo "github.com/slack-go/slack"
)

// NewDataTable uses the first object's key order for every row.
func NewDataTable(content, title string, pageSize int) (Block, error) {
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("--table requires a nonblank --title")
	}
	if pageSize < 0 || pageSize > 100 {
		return nil, errors.New("--page-size must be between 1 and 100")
	}
	rows, err := parseRecords(content, 200)
	if err != nil {
		return nil, err
	}
	keys := rows[0].keys
	if len(keys) > maxTableColumns {
		return nil, fmt.Errorf("table must have at most %d columns", maxTableColumns)
	}
	table := slackgo.NewDataTableBlock(title).WithPageSize(pageSize)
	cells := make([]slackgo.DataTableCell, len(keys))
	for i, key := range keys {
		cells[i] = slackgo.NewDataTableRawTextCell(key)
	}
	table.AddRow(cells...)
	for r, row := range rows {
		if !row.matches(keys) {
			return nil, fmt.Errorf("table row %d must have the same fields as row 1", r+1)
		}
		for c, key := range keys {
			value := row.fields[key]
			if reflect.TypeOf(value) != reflect.TypeOf(rows[0].fields[key]) {
				return nil, fmt.Errorf("table row %d column %d must have the same JSON type as row 1", r+1, c+1)
			}
			switch v := value.(type) {
			case string:
				if strings.TrimSpace(v) == "" {
					return nil, fmt.Errorf("table row %d column %d must not be blank", r+1, c+1)
				}
				cells[c] = slackgo.NewDataTableRawTextCell(v)
			case bool:
				cells[c] = slackgo.NewDataTableRawTextCell(strconv.FormatBool(v))
			case json.Number:
				if !preservesNumber(v) {
					return nil, fmt.Errorf("table row %d column %d would lose precision. Use strings for the entire column", r+1, c+1)
				}
				n, _ := v.Float64()
				cells[c] = slackgo.NewDataTableRawNumberCell(n).WithText(v.String())
			}
		}
		table.AddRow(cells...)
	}
	return table, nil
}

// NewCard treats user-provided strings as literal text.
func NewCard(content, title string) (Block, error) {
	rows, err := parseRecords(content, 0)
	if err != nil {
		return nil, err
	}
	return cardFromRecord(rows[0], title)
}

func cardFromRecord(row dataRecord, title string) (*slackgo.CardBlock, error) {
	card := slackgo.NewCardBlock()
	if title != "" {
		if strings.TrimSpace(title) == "" {
			return nil, errors.New("--title must not be blank")
		}
		card.Title = PlainText(title)
	}
	var image, alt string
	for i, key := range row.keys {
		text, ok := row.fields[key].(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("card field %d must be a nonblank string", i+1)
		}
		switch key {
		case "title":
			if card.Title != nil {
				return nil, errors.New("specify the card title once, in JSON or with --title")
			}
			card.Title = PlainText(text)
		case "subtitle":
			card.Subtitle = PlainText(text)
		case "body":
			card.Body = PlainText(text)
		case "subtext":
			card.Subtext = PlainText(text)
		case "image_url":
			image = linkTarget(text)
			if !validImageTarget(image) {
				return nil, errors.New("card image_url must be an HTTPS URL with a domain name and no credentials or port")
			}
		case "alt_text":
			alt = text
		default:
			return nil, fmt.Errorf("unknown card field %d. Use title, subtitle, body, subtext, image_url or alt_text", i+1)
		}
	}
	if (image == "") != (alt == "") {
		return nil, errors.New("supply both image_url and alt_text for a card image")
	}
	if image != "" {
		card.HeroImage = slackgo.NewImageBlockElement(image, alt)
	}
	return card, nil
}
