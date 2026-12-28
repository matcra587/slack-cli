package slackresponse

import "context"

// HistoryMetadata carries the visibility flag omitted by the SDK's history result.
type HistoryMetadata struct {
	IsLimited *bool `json:"is_limited"`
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
