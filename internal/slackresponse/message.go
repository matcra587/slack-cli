package slackresponse

import (
	"context"
	"slices"
	"strings"
)

type metadataWarningKey struct{}

func WithMetadataWarning(ctx context.Context) (context.Context, *[]string) {
	warnings := new([]string)
	return context.WithValue(ctx, metadataWarningKey{}, warnings), warnings
}

func RecordMetadataWarning(ctx context.Context, warnings ...string) {
	dst, ok := ctx.Value(metadataWarningKey{}).(*[]string)
	if !ok {
		return
	}
	for _, warning := range warnings {
		for _, code := range []string{"metadata_ignored", "invalid_metadata_schema"} {
			if strings.Contains(warning, code) && !slices.Contains(*dst, code) {
				*dst = append(*dst, code)
			}
		}
	}
}
