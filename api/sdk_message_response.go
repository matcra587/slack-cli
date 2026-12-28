package api

import (
	"encoding/json"
	"strings"
)

func validSDKMessageResponse(method string, body []byte) bool {
	var data struct {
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
