package blockkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type dataRecord struct {
	keys   []string
	fields map[string]any
}

// A zero row limit requests one object. Tables and series take an array.
func parseRecords(content string, maxRows int) ([]dataRecord, error) {
	if !utf8.ValidString(content) {
		return nil, errors.New("JSON input must be valid UTF-8")
	}
	// Check the whole document before walking tokens so trailing values and
	// malformed input report a location without quoting the source.
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(content), &raw); err != nil {
		if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
			prefix := content[:max(0, syntax.Offset-1)]
			line := strings.Count(prefix, "\n") + 1
			column := utf8.RuneCountInString(prefix[strings.LastIndexByte(prefix, '\n')+1:]) + 1
			shape := "one JSON object"
			if maxRows > 0 {
				shape = "a JSON array of objects"
			}
			return nil, fmt.Errorf("invalid JSON at line %d, column %d. Supply %s with double-quoted field names", line, column, shape)
		}
		return nil, errors.New("invalid JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if maxRows == 0 {
		record, err := readRecord(dec)
		if err != nil {
			return nil, err
		}
		return []dataRecord{record}, nil
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('[') {
		return nil, errors.New("expected a JSON array of objects")
	}
	var rows []dataRecord
	for dec.More() {
		if len(rows) >= maxRows {
			return nil, fmt.Errorf("JSON array can contain at most %d rows", maxRows)
		}
		row, err := readRecord(dec)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", len(rows)+1, err)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, errors.New("JSON array must not be empty")
	}
	return rows, nil
}

func readRecord(dec *json.Decoder) (dataRecord, error) {
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return dataRecord{}, errors.New("expected a JSON object")
	}
	record := dataRecord{fields: make(map[string]any)}
	for dec.More() {
		position := len(record.keys) + 1
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || strings.TrimSpace(key) == "" {
			return dataRecord{}, fmt.Errorf("JSON field %d has a blank name", position)
		}
		if _, exists := record.fields[key]; exists {
			return dataRecord{}, fmt.Errorf("JSON field %d has a duplicate name", position)
		}
		value, err := dec.Token()
		if err != nil {
			return dataRecord{}, fmt.Errorf("invalid JSON field %d", position)
		}
		switch value.(type) {
		case string, json.Number, bool:
			record.keys = append(record.keys, key)
			record.fields[key] = value
		default:
			return dataRecord{}, fmt.Errorf("JSON field %d must be a string, number or boolean", position)
		}
	}
	if len(record.keys) == 0 {
		return dataRecord{}, errors.New("JSON object must not be empty")
	}
	if _, err := dec.Token(); err != nil {
		return dataRecord{}, errors.New("invalid JSON object")
	}
	return record, nil
}

func (row dataRecord) matches(keys []string) bool {
	if len(row.fields) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := row.fields[key]; !ok {
			return false
		}
	}
	return true
}
