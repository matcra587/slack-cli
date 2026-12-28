package api

import (
	"encoding/json"
	"strings"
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

func validSDKHistoryResponse(body []byte) bool {
	var data struct {
		Messages []messageIdentity `json:"messages"`
	}
	return json.Unmarshal(body, &data) == nil && validMessageList(data.Messages)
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
