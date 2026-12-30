package api

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/matcra587/slack-cli/internal/slackresponse"
)

func validSDKMessageResponse(ctx context.Context, method string, body []byte) bool {
	var data struct {
		Warning          string `json:"warning"`
		ResponseMetadata struct {
			Warnings []string `json:"warnings"`
			Messages []string `json:"messages"`
		} `json:"response_metadata"`
		Permalink        string `json:"permalink"`
		Channel          string `json:"channel"`
		Timestamp        string `json:"ts"`
		MessageTimestamp string `json:"message_ts"`
		ScheduledID      string `json:"scheduled_message_id"`
		Scheduled        *[]struct {
			ID      string `json:"id"`
			Channel string `json:"channel_id"`
			PostAt  *int64 `json:"post_at"`
		} `json:"scheduled_messages"`
	}
	if json.Unmarshal(body, &data) != nil {
		return false
	}
	switch method {
	case "chat.getPermalink":
		return strings.TrimSpace(data.Permalink) != ""
	case "chat.postMessage":
		slackresponse.RecordMetadataWarning(ctx, data.Warning)
		slackresponse.RecordMetadataWarning(ctx, data.ResponseMetadata.Warnings...)
		slackresponse.RecordMetadataWarning(ctx, data.ResponseMetadata.Messages...)
		return strings.TrimSpace(data.Channel) != "" && (strings.TrimSpace(data.Timestamp) != "" || strings.TrimSpace(data.MessageTimestamp) != "")
	case "chat.scheduleMessage":
		return strings.TrimSpace(data.Channel) != "" && strings.TrimSpace(data.ScheduledID) != ""
	case "chat.scheduledMessages.list":
		if data.Scheduled == nil {
			return false
		}
		for _, entry := range *data.Scheduled {
			if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Channel) == "" || entry.PostAt == nil || *entry.PostAt <= 0 {
				return false
			}
		}
	}
	return true
}
