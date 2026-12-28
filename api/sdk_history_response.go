package api

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/matcra587/slack-cli/internal/slackresponse"
)

type messageIdentity struct {
	Timestamp string `json:"ts"`
}

func validMessageList(messages []messageIdentity) bool {
	if messages == nil {
		return false
	}
	for _, message := range messages {
		if strings.TrimSpace(message.Timestamp) == "" {
			return false
		}
	}
	return true
}

func validSDKHistoryResponse(ctx context.Context, body []byte) bool {
	var data struct {
		slackresponse.HistoryMetadata
		Messages []messageIdentity `json:"messages"`
	}
	if json.Unmarshal(body, &data) != nil || !validMessageList(data.Messages) {
		return false
	}
	data.Record(ctx)
	return true
}

func validSDKSearchResponse(method string, body []byte) bool {
	var data struct {
		Messages struct {
			Matches []messageIdentity `json:"matches"`
		} `json:"messages"`
		Files struct {
			Matches []lookupIdentity `json:"matches"`
		} `json:"files"`
	}
	return json.Unmarshal(body, &data) == nil &&
		(method == "search.files" || validMessageList(data.Messages.Matches)) &&
		(method == "search.messages" || validLookupList(data.Files.Matches))
}
