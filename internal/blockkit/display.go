package blockkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	slackgo "github.com/slack-go/slack"
)

type displayLimits struct {
	charts, dataTableText int
}

func (limits *displayLimits) validate(index int, block any) error {
	switch b := block.(type) {
	case slackgo.ContainerBlock:
		return validateContainer(b)
	case slackgo.LayoutBlock:
		return validateLayout(b)
	case slackgo.CarouselBlock:
		return validateCarousel(b)
	case slackgo.TaskCardBlock:
		return validateTask(b)
	case slackgo.PlanBlock:
		return validatePlan(b)
	case planBlock:
		return validatePlan(b.PlanBlock)
	case slackgo.CardBlock:
		return validateCard(index, b)
	case slackgo.DataTableBlock:
		size, err := validateDataTable(index, b)
		if err != nil {
			return err
		}
		limits.dataTableText += size
		if limits.dataTableText > 20000 {
			return errors.New("data_table cells exceed 20000 characters per message")
		}
	case slackgo.DataVisualizationBlock:
		limits.charts++
		if limits.charts > 2 {
			return errors.New("messages may contain at most 2 data_visualization blocks")
		}
		if err := validateChart(b); err != nil {
			return fmt.Errorf("block %d data_visualization: %w", index, err)
		}
	default:
		return fmt.Errorf("block %d unsupported display block", index)
	}
	return nil
}

// Check fields the SDK would discard or decode as a valid zero value.
func checkDisplayInput(index int, raw json.RawMessage, block Block) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	switch block.(type) {
	case *slackgo.ContainerBlock:
		return decoder.Decode(&slackgo.ContainerBlock{})
	case *slackgo.LayoutBlock:
		return decoder.Decode(&slackgo.LayoutBlock{})
	case *slackgo.CarouselBlock:
		return decoder.Decode(&slackgo.CarouselBlock{})
	case *slackgo.TaskCardBlock:
		return decoder.Decode(&slackgo.TaskCardBlock{})
	case *slackgo.PlanBlock:
		return decoder.Decode(&slackgo.PlanBlock{})
	case *slackgo.CardBlock:
		return decoder.Decode(&slackgo.CardBlock{})
	case *slackgo.DataTableBlock:
		var table struct {
			Type, Caption string
			BlockID       string          `json:"block_id"`
			PageSize      json.RawMessage `json:"page_size"`
			RowHeader     json.RawMessage `json:"row_header_column_index"`
			Rows          [][]struct {
				Type, Text string
				Value      *json.Number
				Elements   []any
				Element    json.RawMessage
				Fallback   json.RawMessage
			}
		}
		if err := decoder.Decode(&table); err != nil {
			return err
		}
		if table.PageSize != nil && (string(table.PageSize) == "0" || string(table.PageSize) == "null") {
			return errors.New("data_table page_size must be 1 to 100")
		}
		if string(table.RowHeader) == "null" {
			return errors.New("data_table row_header_column_index must be an integer")
		}
		for _, row := range table.Rows {
			for _, cell := range row {
				if cell.Type == "action_cell" {
					return errors.New("data_table action_cell is unsupported")
				}
				if cell.Type == "rich_text" {
					if err := validateRawRichTextObject(index, "data_table rich_text", map[string]any{"elements": cell.Elements}); err != nil {
						return err
					}
				}
				if cell.Type == "raw_number" {
					if err := checkNumber("raw_number", cell.Value); err != nil {
						return err
					}
				}
				if cell.Element != nil || cell.Fallback != nil ||
					(cell.Type != "raw_number" && cell.Value != nil) ||
					(cell.Type != "rich_text" && cell.Elements != nil) ||
					(cell.Type == "rich_text" && cell.Text != "") {
					return fmt.Errorf("unexpected field in data_table %s cell", cell.Type)
				}
			}
		}
	case *slackgo.DataVisualizationBlock:
		var chart struct {
			Type, Title string
			BlockID     string `json:"block_id"`
			Chart       struct {
				Type     string
				Segments []struct {
					Label string
					Value *json.Number
				}
				AxisConfig *slackgo.DataVisualizationAxisConfig `json:"axis_config"`
				Series     []struct {
					Name string
					Data []struct {
						Label string
						Value *json.Number
					}
				}
			}
		}
		if err := decoder.Decode(&chart); err != nil {
			return err
		}
		c := chart.Chart
		if c.Type == "pie" && (c.Series != nil || c.AxisConfig != nil) {
			return errors.New("pie chart cannot include series or axis_config")
		}
		if c.Type != "pie" && c.Segments != nil {
			return errors.New("series chart cannot include segments")
		}
		for _, segment := range c.Segments {
			if err := checkNumber("pie segment", segment.Value); err != nil {
				return err
			}
		}
		for _, series := range c.Series {
			for _, point := range series.Data {
				if err := checkNumber("chart data point", point.Value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateCard(index int, card slackgo.CardBlock) error {
	if card.Actions != nil {
		return fmt.Errorf("block %d card actions are unsupported", index)
	}
	if card.HeroImage == nil && card.Title == nil && card.Body == nil {
		return fmt.Errorf("block %d card requires hero_image, title or body", index)
	}
	if card.Icon != nil && card.SlackIcon != nil {
		return fmt.Errorf("block %d card accepts only one of icon and slack_icon", index)
	}
	if icon := card.SlackIcon; icon != nil && (icon.Type != "icon" || icon.Name == "") {
		return fmt.Errorf("block %d card slack_icon requires type icon and name", index)
	}
	for _, img := range []*slackgo.ImageBlockElement{card.HeroImage, card.Icon} {
		if img == nil {
			continue
		}
		if img.Type != "image" || img.ImageURL != nil && img.SlackFile != nil {
			return fmt.Errorf("block %d card requires an image with one source", index)
		}
		if err := validateImageElement(index, img); err != nil {
			return err
		}
		if img.ImageURL != nil && utf8.RuneCountInString(*img.ImageURL) > 3000 || utf8.RuneCountInString(img.AltText) > 2000 {
			return fmt.Errorf("block %d card image_url exceeds 3000 or alt_text exceeds 2000 characters", index)
		}
	}
	for _, field := range []struct {
		label string
		text  *TextObject
		limit int
	}{
		{"title", card.Title, 150}, {"subtitle", card.Subtitle, 150}, {"body", card.Body, 200}, {"subtext", card.Subtext, 200},
	} {
		if field.text != nil {
			if err := validateTextObject(index, "card "+field.label, field.text, field.limit); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateDataTable(index int, table slackgo.DataTableBlock) (int, error) {
	if table.Caption == "" {
		return 0, fmt.Errorf("block %d data_table caption is required", index)
	}
	if len(table.Rows) < 2 || len(table.Rows) > 201 {
		return 0, fmt.Errorf("block %d data_table requires 2 to 201 rows", index)
	}
	columns := len(table.Rows[0])
	if columns < 1 || columns > maxTableColumns {
		return 0, fmt.Errorf("block %d data_table requires 1 to %d columns", index, maxTableColumns)
	}
	if table.PageSize < 0 || table.PageSize > 100 {
		return 0, fmt.Errorf("block %d data_table page_size must be 1 to 100", index)
	}
	if table.RowHeaderColumnIndex < 0 || table.RowHeaderColumnIndex >= columns {
		return 0, fmt.Errorf("block %d data_table row_header_column_index is outside the columns", index)
	}
	var total int
	for r, row := range table.Rows {
		if len(row) != columns {
			return 0, fmt.Errorf("block %d data_table row %d must have %d columns", index, r, columns)
		}
		for c, cell := range row {
			var text string
			switch v := elementValue(cell).(type) {
			case slackgo.DataTableRawTextCell:
				text = v.Text
			case slackgo.DataTableRawNumberCell:
				text = v.Text
			case slackgo.DataTableRichTextCell:
				if r == 0 {
					return 0, fmt.Errorf("block %d data_table header cannot contain rich_text", index)
				}
				if err := validateRichTextElements(index, v.Elements); err != nil {
					return 0, err
				}
				text = RichTextPlain(&RichTextBlock{Elements: v.Elements})
			default:
				return 0, fmt.Errorf("block %d data_table cell %d:%d requires raw_text, raw_number or rich_text", index, r, c)
			}
			if text == "" {
				return 0, fmt.Errorf("block %d data_table cell %d:%d text is required", index, r, c)
			}
			total += utf8.RuneCountInString(text)
		}
	}
	return total, nil
}

func validateChart(block slackgo.DataVisualizationBlock) error {
	if !chartLabel(block.Title, 50) {
		return errors.New("title must be 1 to 50 characters")
	}
	switch chart := elementValue(block.Chart).(type) {
	case slackgo.DataVisualizationPieChart:
		if len(chart.Segments) < 1 || len(chart.Segments) > 12 {
			return errors.New("pie chart requires 1 to 12 segments")
		}
		for _, segment := range chart.Segments {
			if !chartLabel(segment.Label, 20) || segment.Value <= 0 {
				return errors.New("pie segments require a label of 1 to 20 characters and a positive value")
			}
		}
		return nil
	case slackgo.DataVisualizationBarChart:
		return validateSeries(chart.AxisConfig, chart.Series)
	case slackgo.DataVisualizationLineChart:
		return validateSeries(chart.AxisConfig, chart.Series)
	case slackgo.DataVisualizationAreaChart:
		return validateSeries(chart.AxisConfig, chart.Series)
	default:
		return errors.New("chart must be pie, bar, line or area")
	}
}

func chartLabel(text string, max int) bool { return text != "" && utf8.RuneCountInString(text) <= max }

func validateSeries(axis slackgo.DataVisualizationAxisConfig, series []slackgo.DataVisualizationDataSeries) error {
	if len(series) < 1 || len(series) > 12 {
		return errors.New("chart requires 1 to 12 series")
	}
	if len(axis.Categories) < 1 || len(axis.Categories) > 20 {
		return errors.New("axis_config requires 1 to 20 categories")
	}
	if utf8.RuneCountInString(axis.XLabel) > 50 || utf8.RuneCountInString(axis.YLabel) > 50 {
		return errors.New("axis labels must be at most 50 characters")
	}
	categories := map[string]bool{}
	for _, category := range axis.Categories {
		if !chartLabel(category, 20) || categories[category] {
			return errors.New("categories must be unique and 1 to 20 characters")
		}
		categories[category] = true
	}
	names := map[string]bool{}
	for _, s := range series {
		if !chartLabel(s.Name, 20) || names[s.Name] {
			return errors.New("series names must be unique and 1 to 20 characters")
		}
		names[s.Name] = true
		if len(s.Data) != len(categories) {
			return errors.New("each series requires one point per category")
		}
		seen := map[string]bool{}
		for _, point := range s.Data {
			if !categories[point.Label] || seen[point.Label] {
				return errors.New("point labels must match each category exactly once")
			}
			seen[point.Label] = true
		}
	}
	return nil
}
