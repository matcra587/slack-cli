package slackresponse

import (
	"context"
	"encoding/json"
)

type EventMetadata struct {
	EventType    string          `json:"event_type"`
	EventPayload json.RawMessage `json:"event_payload,omitempty"`
}

type HistoryMessage struct {
	Timestamp string         `json:"ts"`
	Metadata  *EventMetadata `json:"metadata"`
}

// HistoryMetadata preserves the visibility flag and exact payload numbers across SDK decoding.
type HistoryMetadata struct {
	Messages  []HistoryMessage `json:"messages"`
	IsLimited *bool            `json:"is_limited"`
}

type historyKey struct{}

func WithHistoryMetadata(ctx context.Context) (context.Context, *HistoryMetadata) {
	meta := &HistoryMetadata{}
	return context.WithValue(ctx, historyKey{}, meta), meta
}

func (m HistoryMetadata) Record(ctx context.Context) {
	if dst, ok := ctx.Value(historyKey{}).(*HistoryMetadata); ok {
		*dst = m
	}
}
