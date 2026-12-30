package blockkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	slackgo "github.com/slack-go/slack"
)

const (
	maxBlocks       = 50
	maxBlockIDLen   = 255
	maxSectionText  = 3000
	maxSectionItems = 10
	maxFieldText    = 2000
	maxContextItems = 10
	maxTableRows    = 100
	maxTableColumns = 20
	maxHeaderText   = 150
	maxMarkdownText = 12000
	maxTableText    = 10000
)

// DecodeBlocks checks fields that would otherwise be lost during SDK decoding.
func DecodeBlocks(input []byte) ([]Block, error) {
	var parsed slackgo.Blocks
	if err := json.Unmarshal(input, &parsed); err != nil {
		return nil, errors.New("blocks contain invalid or unsupported Block Kit JSON")
	}
	for _, block := range parsed.BlockSet {
		switch block.(type) {
		case *RichTextBlock, *TableBlock, *slackgo.CardBlock, *slackgo.DataTableBlock, *slackgo.DataVisualizationBlock, *slackgo.ContainerBlock, *slackgo.LayoutBlock, *slackgo.CarouselBlock, *slackgo.TaskCardBlock, *slackgo.PlanBlock:
		default:
			continue
		}
		if err := checkBlockInput(input, parsed.BlockSet); err != nil {
			return nil, err
		}
		break
	}
	if parsed.BlockSet == nil {
		return []Block{}, nil
	}

	for i, b := range parsed.BlockSet {
		if p, ok := b.(*slackgo.PlanBlock); ok && p != nil {
			parsed.BlockSet[i] = &planBlock{*p}
		}
	}
	return parsed.BlockSet, nil
}

func checkBlockInput(input []byte, blocks []Block) error {
	var source []json.RawMessage
	if err := json.Unmarshal(input, &source); err != nil {
		return err
	}
	if len(source) != len(blocks) {
		return errors.New("invalid Block Kit block count")
	}
	for i, block := range blocks {
		switch block.(type) {
		case *RichTextBlock, *TableBlock, *slackgo.LayoutBlock, *slackgo.DataTableBlock:
			var value any
			if err := json.Unmarshal(source[i], &value); err != nil {
				return fmt.Errorf("block %d invalid rich text input", i)
			}
			if err := checkTagInput(i, value); err != nil {
				return err
			}
		}
		var err error
		if table, ok := block.(*TableBlock); ok {
			err = checkTableInput(source[i], table)
		} else {
			err = checkDisplayInput(i, source[i], block)
		}
		if err != nil {
			return fmt.Errorf("block %d: %w", i, err)
		}
	}
	return nil
}

func checkTableInput(input json.RawMessage, parsed *TableBlock) error {
	var table struct {
		ColumnSettings json.RawMessage `json:"column_settings"`
		Rows           [][]struct {
			Type  string
			Value *json.Number
		}
	}
	if err := json.Unmarshal(input, &table); err != nil {
		return errors.New("invalid table cells")
	}
	if err := checkColumnSettings(table.ColumnSettings, parsed); err != nil {
		return err
	}
	for _, row := range table.Rows {
		for _, cell := range row {
			if cell.Type == "raw_number" {
				if err := checkNumber("raw_number", cell.Value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkNumber(label string, value *json.Number) error {
	if value == nil {
		return fmt.Errorf("%s value is required", label)
	}
	if !preservesNumber(*value) {
		return fmt.Errorf("%s value would lose precision", label)
	}
	return nil
}

// Compare decimal values after the SDK's float64 round trip. Slack can
// receive 0.10 as 0.1, but an order number must never be rounded.
func preservesNumber(number json.Number) bool {
	value, err := number.Float64()
	if err != nil {
		return false
	}
	wire := strconv.FormatFloat(value, 'g', -1, 64)
	if wire == number.String() {
		return true
	}
	digits, scale := decimalParts(number.String())
	wireDigits, wireScale := decimalParts(wire)
	return digits == wireDigits && scale == wireScale
}

func decimalParts(s string) (string, int64) {
	var exponent int64
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exponent, _ = strconv.ParseInt(s[i+1:], 10, 64)
		s = s[:i]
	}
	whole, fraction, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "", 0
	}
	return strings.TrimRight(digits, "0"), exponent + int64(len(digits)-len(fraction))
}

// The SDK decodes pointers but also accepts values from constructors.
func elementValue(element any) any {
	v := reflect.Indirect(reflect.ValueOf(element))
	if !v.IsValid() {
		return nil
	}
	return v.Interface()
}

func ValidateBlocks(blocks []Block) error {
	if len(blocks) > maxBlocks {
		return fmt.Errorf("block count exceeds %d", maxBlocks)
	}
	var markdown int
	var table bool
	var display displayLimits
	for i, block := range blocks {
		value := elementValue(block)
		if value == nil {
			return fmt.Errorf("block %d is nil", i)
		}
		if err := validateBlockID(i, block.ID()); err != nil {
			return err
		}
		switch b := value.(type) {
		case SectionBlock:
			if err := validateSectionBlock(i, &b); err != nil {
				return err
			}
		case ContextBlock:
			if err := validateContext(i, b); err != nil {
				return err
			}
		case DividerBlock:
		case HeaderBlock:
			if b.Text == nil || b.Text.Type != TextTypePlain {
				return fmt.Errorf("block %d header requires plain_text", i)
			}
			if err := validateTextObject(i, "header", b.Text, maxHeaderText); err != nil {
				return err
			}
		case MarkdownBlock:
			if b.Text == "" {
				return fmt.Errorf("block %d markdown text is required", i)
			}
			markdown += utf8.RuneCountInString(b.Text)
			if markdown > maxMarkdownText {
				return fmt.Errorf("markdown blocks exceed %d characters", maxMarkdownText)
			}
		case ImageBlock:
			if err := validateImage(i, b.ImageURL, b.SlackFile, b.AltText); err != nil {
				return err
			}
		case FileBlock:
			if b.ExternalID == "" || b.Source == "" {
				return fmt.Errorf("block %d file external_id and source are required", i)
			}
			return fmt.Errorf("block %d file blocks cannot be posted directly", i)
		case TableBlock:
			if table {
				return errors.New("messages may contain only one table block")
			}
			table = true
			if err := validateTable(i, &b); err != nil {
				return err
			}
		case slackgo.CardBlock, slackgo.DataTableBlock, slackgo.DataVisualizationBlock, slackgo.ContainerBlock, slackgo.LayoutBlock, slackgo.CarouselBlock, slackgo.TaskCardBlock, slackgo.PlanBlock, planBlock:
			if err := display.validate(i, b); err != nil {
				return err
			}
		case RichTextBlock:
			if err := validateRichTextElements(i, b.Elements); err != nil {
				return err
			}
		default:
			return fmt.Errorf("block %d has unsupported type %T", i, block)
		}
	}
	return nil
}

func validateContext(index int, b ContextBlock) error {
	elements := b.ContextElements.Elements
	if len(elements) == 0 {
		return fmt.Errorf("block %d context elements are required", index)
	}
	if len(elements) > maxContextItems {
		return fmt.Errorf("block %d context elements exceed %d", index, maxContextItems)
	}
	for _, element := range elements {
		switch e := elementValue(element).(type) {
		case TextObject:
			if err := validateTextObject(index, "context", &e, maxSectionText); err != nil {
				return err
			}
		case slackgo.ImageBlockElement:
			if err := validateImageElement(index, &e); err != nil {
				return err
			}
		default:
			return fmt.Errorf("block %d context requires text or image elements", index)
		}
	}
	return nil
}

func validateImageElement(index int, image *slackgo.ImageBlockElement) error {
	var url string
	if image.ImageURL != nil {
		url = *image.ImageURL
	}
	return validateImage(index, url, image.SlackFile, image.AltText)
}

func validateImage(index int, url string, file *slackgo.SlackFileObject, alt string) error {
	if url == "" && (file == nil || file.ID == "" && file.URL == "") {
		return fmt.Errorf("block %d image_url or slack_file is required", index)
	}
	if alt == "" {
		return fmt.Errorf("block %d alt_text is required", index)
	}
	return nil
}

// TagColors returns Slack's supported rich text tag colors.
func TagColors() []string {
	return []string{
		string(slackgo.RichTextTagColorGray),
		string(slackgo.RichTextTagColorBrown),
		string(slackgo.RichTextTagColorPurple),
		string(slackgo.RichTextTagColorIndigo),
		string(slackgo.RichTextTagColorBlue),
		string(slackgo.RichTextTagColorGreen),
		string(slackgo.RichTextTagColorYellow),
		string(slackgo.RichTextTagColorOrange),
		string(slackgo.RichTextTagColorRed),
	}
}

// The SDK maps omitted, null and empty colors to the same Go value.
// Only an omitted color requests Slack's default.
func checkTagInput(index int, value any) error {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if err := checkTagInput(index, item); err != nil {
				return err
			}
		}
	case map[string]any:
		if v["type"] == "tag" {
			text, _ := v["text"].(string)
			color, ok := v["color"].(string)
			if _, present := v["color"]; present && (!ok || color == "") {
				return fmt.Errorf("block %d tag color must be a non-empty string", index)
			}
			return validateTag(index, text, color)
		}
		for _, key := range []string{"elements", "rows", "items", "block"} {
			if child, ok := v[key]; ok {
				if err := checkTagInput(index, child); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateTag(index int, text, color string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("block %d tag requires text", index)
	}
	if color != "" && !slices.Contains(TagColors(), color) {
		return fmt.Errorf("block %d tag color must be one of %s", index, strings.Join(TagColors(), ", "))
	}
	return nil
}

func validateRichTextElements(index int, elements []slackgo.RichTextElement) error {
	for _, element := range elements {
		var children []slackgo.RichTextSectionElement
		switch e := elementValue(element).(type) {
		case slackgo.RichTextSection:
			children = e.Elements
		case slackgo.RichTextPreformatted:
			if len(e.Elements) == 0 {
				return fmt.Errorf("block %d rich_text_preformatted requires elements", index)
			}
			for _, child := range e.Elements {
				switch value := elementValue(child).(type) {
				case slackgo.RichTextSectionTextElement:
					if value.Text == "" {
						return fmt.Errorf("block %d rich_text_preformatted text is required", index)
					}
				case slackgo.RichTextSectionLinkElement:
					if strings.TrimSpace(value.URL) == "" {
						return fmt.Errorf("block %d rich_text_preformatted link requires url", index)
					}
				default:
					return fmt.Errorf("block %d rich_text_preformatted accepts only text and link elements", index)
				}
			}
		case slackgo.RichTextQuote:
			children = e.Elements
		case slackgo.RichTextList:
			if err := validateRichTextElements(index, e.Elements); err != nil {
				return err
			}
		}
		for _, child := range children {
			value := elementValue(child)
			if tag, ok := value.(slackgo.RichTextSectionTagElement); ok {
				if err := validateTag(index, tag.Text, string(tag.Color)); err != nil {
					return err
				}
			}
			if mention, ok := value.(slackgo.RichTextSectionMessageMentionElement); ok && (mention.ChannelID == "" || mention.MessageTimestamp == "") {
				return fmt.Errorf("block %d message_mention requires channel_id and message_ts", index)
			}
		}
	}
	return nil
}

func ValidateRawBlocks(blocks []map[string]any) error {
	if len(blocks) > maxBlocks {
		return fmt.Errorf("block count exceeds %d", maxBlocks)
	}

	tableCount := 0
	var display displayLimits
	for i, block := range blocks {
		blockType, _ := block["type"].(string)
		if blockType == "" {
			return fmt.Errorf("block %d type is required", i)
		}
		if err := validateRawBlockID(i, block); err != nil {
			return err
		}
		switch blockType {
		case "section":
			if err := validateRawSectionBlock(i, block); err != nil {
				return err
			}
		case "context":
			if err := validateRawContextBlock(i, block); err != nil {
				return err
			}
		case "card", "data_table", "data_visualization", "container", "layout", "carousel", "task_card", "plan":
			raw, err := json.Marshal([]map[string]any{block})
			if err != nil {
				return err
			}
			decoded, err := DecodeBlocks(raw)
			if err != nil {
				return fmt.Errorf("block %d: %w", i, err)
			}
			if err := display.validate(i, elementValue(decoded[0])); err != nil {
				return err
			}
		case "divider", "header", "markdown":
		case "image":
			if err := validateRawImageBlock(i, block); err != nil {
				return err
			}
		case "file":
			if err := validateRawFileBlock(i, block); err != nil {
				return err
			}
		case "rich_text":
			if err := validateRawRichTextObject(i, "rich_text", block); err != nil {
				return err
			}
		case "table":
			tableCount++
			if tableCount > 1 {
				return errors.New("messages may contain only one table block")
			}
			if err := validateRawTableBlock(i, block); err != nil {
				return err
			}
		default:
			return fmt.Errorf("block %d unsupported block type %q", i, blockType)
		}
	}
	return nil
}

func validateRawBlockID(index int, block map[string]any) error {
	id, _ := block["block_id"].(string)
	if len(id) > maxBlockIDLen {
		return fmt.Errorf("block %d block_id exceeds %d characters", index, maxBlockIDLen)
	}
	return nil
}

func validateRawSectionBlock(index int, block map[string]any) error {
	text, hasText := block["text"].(map[string]any)
	fields, hasFields := block["fields"].([]any)
	if !hasText && !hasFields {
		return fmt.Errorf("block %d section text or fields are required", index)
	}
	if hasText {
		if err := validateRawTextObject(index, "section text", text, maxSectionText); err != nil {
			return err
		}
	}
	if hasFields {
		if len(fields) == 0 {
			return fmt.Errorf("block %d section fields are empty", index)
		}
		if len(fields) > maxSectionItems {
			return fmt.Errorf("block %d section fields exceed %d", index, maxSectionItems)
		}
		for fieldIndex, field := range fields {
			fieldObject, ok := field.(map[string]any)
			if !ok {
				return fmt.Errorf("block %d section field %d must be a text object", index, fieldIndex)
			}
			if err := validateRawTextObject(index, fmt.Sprintf("section field %d", fieldIndex), fieldObject, maxFieldText); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRawContextBlock(index int, block map[string]any) error {
	elements, ok := block["elements"].([]any)
	if !ok || len(elements) == 0 {
		return fmt.Errorf("block %d context elements are required", index)
	}
	if len(elements) > maxContextItems {
		return fmt.Errorf("block %d context elements exceed %d", index, maxContextItems)
	}
	for elementIndex, element := range elements {
		elementObject, ok := element.(map[string]any)
		if !ok {
			return fmt.Errorf("block %d context element %d must be an object", index, elementIndex)
		}
		elementType, _ := elementObject["type"].(string)
		switch elementType {
		case TextTypeMarkdown, TextTypePlain:
			if err := validateRawTextObject(index, fmt.Sprintf("context element %d", elementIndex), elementObject, maxSectionText); err != nil {
				return err
			}
		case "image":
			if _, ok := elementObject["image_url"].(string); !ok || elementObject["image_url"] == "" {
				return fmt.Errorf("block %d context image element %d image_url is required", index, elementIndex)
			}
			if _, ok := elementObject["alt_text"].(string); !ok || elementObject["alt_text"] == "" {
				return fmt.Errorf("block %d context image element %d alt_text is required", index, elementIndex)
			}
		default:
			return fmt.Errorf("block %d context element %d unsupported type %q", index, elementIndex, elementType)
		}
	}
	return nil
}

func validateRawImageBlock(index int, block map[string]any) error {
	imageURL, _ := block["image_url"].(string)
	_, hasSlackFile := block["slack_file"].(map[string]any)
	if imageURL == "" && !hasSlackFile {
		return fmt.Errorf("block %d image_url or slack_file is required", index)
	}
	if value, _ := block["alt_text"].(string); value == "" {
		return fmt.Errorf("block %d alt_text is required", index)
	}
	return nil
}

func validateRawFileBlock(index int, block map[string]any) error {
	externalID, _ := block["external_id"].(string)
	source, _ := block["source"].(string)
	if externalID == "" || source == "" {
		return fmt.Errorf("block %d file external_id and source are required", index)
	}
	return nil
}

func validAlignment(align string) bool {
	return align == "left" || align == "center" || align == "right"
}

func checkColumnSettings(raw json.RawMessage, table *TableBlock) error {
	if raw == nil {
		return nil
	}
	var settings []any
	if err := json.Unmarshal(raw, &settings); err != nil || len(settings) != len(table.ColumnSettings) {
		return errors.New("invalid table column settings")
	}
	if err := validateColumnSettings(settings); err != nil {
		return err
	}
	// The SDK serializes an omitted alignment as an invalid empty string.
	for i := range table.ColumnSettings {
		if table.ColumnSettings[i].Align == "" {
			table.ColumnSettings[i].Align = slackgo.ColumnAlignmentLeft
		}
	}
	return nil
}

func validateColumnSettings(settings []any) error {
	if settings == nil || len(settings) > maxTableColumns {
		return errors.New("invalid table column_settings")
	}
	for i, value := range settings {
		setting, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("table column setting %d must be an object", i)
		}
		if value, present := setting["align"]; present {
			align, _ := value.(string)
			if !validAlignment(align) {
				return fmt.Errorf("table column %d has invalid alignment", i)
			}
		}
		if value, present := setting["is_wrapped"]; present {
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("table column %d is_wrapped must be a boolean", i)
			}
		}
	}
	return nil
}

func validateRawTableBlock(index int, block map[string]any) error {
	rows, ok := block["rows"].([]any)
	if !ok || len(rows) == 0 {
		return fmt.Errorf("block %d table rows are required", index)
	}
	var settings []any
	if value, present := block["column_settings"]; present {
		settings, _ = value.([]any)
		if err := validateColumnSettings(settings); err != nil {
			return fmt.Errorf("block %d: %w", index, err)
		}
	}
	if len(rows) > maxTableRows {
		return fmt.Errorf("block %d table rows exceed %d", index, maxTableRows)
	}
	width := 0
	for rowIndex, row := range rows {
		cells, ok := row.([]any)
		if !ok || len(cells) == 0 {
			return fmt.Errorf("block %d table row %d is empty", index, rowIndex)
		}
		width = max(width, len(cells))
		if len(cells) > maxTableColumns {
			return fmt.Errorf("block %d table row %d exceeds %d columns", index, rowIndex, maxTableColumns)
		}
		for cellIndex, cell := range cells {
			cellObject, ok := cell.(map[string]any)
			if !ok {
				return fmt.Errorf("block %d table cell %d:%d must be an object", index, rowIndex, cellIndex)
			}
			if cellType, _ := cellObject["type"].(string); cellType != "rich_text" {
				return fmt.Errorf("block %d table cell %d:%d must be rich_text", index, rowIndex, cellIndex)
			}
			if err := validateRawRichTextObject(index, fmt.Sprintf("table cell %d:%d rich_text", rowIndex, cellIndex), cellObject); err != nil {
				return err
			}
		}
	}
	if len(settings) > width {
		return fmt.Errorf("block %d table has too many column settings", index)
	}
	return nil
}

func validateRawRichTextObject(index int, label string, block map[string]any) error {
	elements, ok := block["elements"].([]any)
	if !ok {
		return fmt.Errorf("block %d %s elements are required", index, label)
	}
	for elementIndex, element := range elements {
		elementObject, ok := element.(map[string]any)
		if !ok {
			return fmt.Errorf("block %d %s element %d must be an object", index, label, elementIndex)
		}
		elementType, _ := elementObject["type"].(string)
		if elementType == "" {
			return fmt.Errorf("block %d %s element %d type is required", index, label, elementIndex)
		}
		switch elementType {
		case "rich_text_section", "rich_text_list", "rich_text_quote", "rich_text_preformatted":
			childElements, ok := elementObject["elements"].([]any)
			if !ok {
				return fmt.Errorf("block %d %s element %d elements are required", index, label, elementIndex)
			}
			if err := validateRawRichTextChildElements(index, fmt.Sprintf("%s element %d %s", label, elementIndex, elementType), elementType, childElements); err != nil {
				return err
			}
		default:
			return fmt.Errorf("block %d %s element %d unsupported type %q", index, label, elementIndex, elementType)
		}
	}
	return nil
}

func validateRawRichTextChildElements(index int, label, parentType string, elements []any) error {
	if parentType == "rich_text_preformatted" && len(elements) == 0 {
		return fmt.Errorf("block %d %s requires elements", index, label)
	}
	for childIndex, child := range elements {
		childObject, ok := child.(map[string]any)
		if !ok {
			return fmt.Errorf("block %d %s element %d must be an object", index, label, childIndex)
		}
		childType, _ := childObject["type"].(string)
		if childType == "" {
			return fmt.Errorf("block %d %s element %d type is required", index, label, childIndex)
		}
		if parentType == "rich_text_preformatted" && childType != "text" && childType != "link" {
			return fmt.Errorf("block %d %s accepts only text and link elements", index, label)
		}
		if parentType == "rich_text_list" {
			if childType != "rich_text_section" {
				return fmt.Errorf("block %d %s element %d unsupported type %q", index, label, childIndex, childType)
			}
			sectionElements, ok := childObject["elements"].([]any)
			if !ok {
				return fmt.Errorf("block %d %s element %d elements are required", index, label, childIndex)
			}
			if err := validateRawRichTextChildElements(index, fmt.Sprintf("%s element %d rich_text_section", label, childIndex), "rich_text_section", sectionElements); err != nil {
				return err
			}
			continue
		}
		if err := validateRawRichTextSectionChild(index, label, childIndex, childType, childObject); err != nil {
			return err
		}
	}
	return nil
}

func validateRawRichTextSectionChild(index int, label string, childIndex int, childType string, child map[string]any) error {
	requiredField := ""
	switch childType {
	case "text":
		requiredField = "text"
	case "emoji":
		requiredField = "name"
	case "link":
		requiredField = "url"
	case "user":
		requiredField = "user_id"
	case "message_mention":
		requiredField = "channel_id"
		if timestamp, _ := child["message_ts"].(string); timestamp == "" {
			return fmt.Errorf("block %d %s element %d message_ts is required", index, label, childIndex)
		}
	case "channel":
		requiredField = "channel_id"
	case "usergroup":
		requiredField = "usergroup_id"
	case "broadcast":
		requiredField = "range"
	case "date":
		timestamp, ok := child["timestamp"]
		if !ok {
			return fmt.Errorf("block %d %s element %d timestamp is required", index, label, childIndex)
		}
		if !isNumericTimestamp(timestamp) {
			return fmt.Errorf("block %d %s element %d timestamp must be numeric", index, label, childIndex)
		}
		requiredField = "format"
	case "team":
		requiredField = "team_id"
	case "tag":
		return checkTagInput(index, child)
	case "color":
		requiredField = "value"
	default:
		return fmt.Errorf("block %d %s element %d unsupported type %q", index, label, childIndex, childType)
	}
	if value, _ := child[requiredField].(string); value == "" {
		return fmt.Errorf("block %d %s element %d %s is required", index, label, childIndex, requiredField)
	}
	return nil
}

func isNumericTimestamp(value any) bool {
	switch value.(type) {
	case int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64,
		json.Number:
		return true
	default:
		return false
	}
}

func validateRawTextObject(index int, label string, text map[string]any, maxLength int) error {
	textType, _ := text["type"].(string)
	if textType != TextTypeMarkdown && textType != TextTypePlain {
		return fmt.Errorf("block %d %s type must be mrkdwn or plain_text", index, label)
	}
	value, _ := text["text"].(string)
	if value == "" {
		return fmt.Errorf("block %d %s text is required", index, label)
	}
	if utf8.RuneCountInString(value) > maxLength {
		return fmt.Errorf("block %d %s text exceeds %d characters", index, label, maxLength)
	}
	return nil
}

func validateSectionBlock(index int, block *SectionBlock) error {
	if block.Accessory != nil && block.Accessory.ImageElement != nil {
		if err := validateImageElement(index, block.Accessory.ImageElement); err != nil {
			return err
		}
	}
	if block.Text == nil && len(block.Fields) == 0 {
		return fmt.Errorf("block %d section text or fields are required", index)
	}
	if block.Text != nil {
		if err := validateTextObject(index, "section text", block.Text, maxSectionText); err != nil {
			return err
		}
	}
	if len(block.Fields) > maxSectionItems {
		return fmt.Errorf("block %d section fields exceed %d", index, maxSectionItems)
	}
	for fieldIndex, field := range block.Fields {
		if field == nil {
			return fmt.Errorf("block %d section field %d must be a text object", index, fieldIndex)
		}
		if err := validateTextObject(index, fmt.Sprintf("section field %d", fieldIndex), field, maxFieldText); err != nil {
			return err
		}
	}
	return nil
}

func validateTextObject(index int, label string, text *TextObject, maxLength int) error {
	if text.Type != TextTypeMarkdown && text.Type != TextTypePlain {
		return fmt.Errorf("block %d %s type must be mrkdwn or plain_text", index, label)
	}
	if text.Text == "" {
		return fmt.Errorf("block %d %s text is required", index, label)
	}
	if utf8.RuneCountInString(text.Text) > maxLength {
		return fmt.Errorf("block %d %s exceeds %d characters", index, label, maxLength)
	}
	return nil
}

func validateBlockID(index int, id string) error {
	if len(id) > maxBlockIDLen {
		return fmt.Errorf("block %d block_id exceeds %d characters", index, maxBlockIDLen)
	}
	return nil
}

func validateTable(index int, block *TableBlock) error {
	if len(block.Rows) == 0 {
		return fmt.Errorf("block %d table rows are required", index)
	}
	width := 0
	for _, row := range block.Rows {
		width = max(width, len(row))
	}
	if len(block.ColumnSettings) > min(width, maxTableColumns) {
		return fmt.Errorf("block %d table has too many column settings", index)
	}
	for j, setting := range block.ColumnSettings {
		if !validAlignment(string(setting.Align)) {
			return fmt.Errorf("block %d table column %d has invalid alignment", index, j)
		}
	}
	if len(block.Rows) > maxTableRows {
		return fmt.Errorf("block %d table rows exceed %d", index, maxTableRows)
	}
	var total int
	for rowIndex, row := range block.Rows {
		if len(row) == 0 {
			return fmt.Errorf("block %d table row %d is empty", index, rowIndex)
		}
		if len(row) > maxTableColumns {
			return fmt.Errorf("block %d table row %d exceeds %d columns", index, rowIndex, maxTableColumns)
		}
		for colIndex, cell := range row {
			switch typed := elementValue(cell).(type) {
			case slackgo.TableRichTextCell:
				if err := validateRichTextElements(index, typed.Elements); err != nil {
					return err
				}
			case slackgo.TableRawTextCell, slackgo.TableRawNumberCell:
			default:
				return fmt.Errorf("block %d table cell %d:%d is invalid", index, rowIndex, colIndex)
			}
			total += utf8.RuneCountInString(tableCellPlain(cell))
			if total > maxTableText {
				return fmt.Errorf("block %d table exceeds %d characters", index, maxTableText)
			}
		}
	}
	return nil
}
