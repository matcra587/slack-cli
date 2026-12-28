package api

import (
	"encoding/json"
	"strings"
)

func validSDKOrganizationResponse(method string, body []byte) bool {
	var value struct {
		DND       *bool                       `json:"dnd_enabled"`
		Snooze    *bool                       `json:"snooze_enabled"`
		Users     *map[string]json.RawMessage `json:"users"`
		Items     *[]json.RawMessage          `json:"items"`
		Bookmarks *[]struct {
			ID      string `json:"id"`
			Channel string `json:"channel_id"`
		} `json:"bookmarks"`
		Bookmark *struct {
			ID      string `json:"id"`
			Channel string `json:"channel_id"`
		} `json:"bookmark"`
	}
	if json.Unmarshal(body, &value) != nil {
		return false
	}
	switch method {
	case "dnd.info":
		return value.DND != nil
	case "dnd.setSnooze", "dnd.endSnooze":
		return value.Snooze != nil
	case "dnd.teamInfo":
		if value.Users == nil {
			return false
		}
		for id, raw := range *value.Users {
			var status struct {
				Enabled *bool `json:"dnd_enabled"`
			}
			if strings.TrimSpace(id) == "" || json.Unmarshal(raw, &status) != nil || status.Enabled == nil {
				return false
			}
		}
		return true
	case "pins.list":
		if value.Items == nil {
			return false
		}
		for _, raw := range *value.Items {
			var item struct {
				Type    string `json:"type"`
				Message *struct {
					TS string `json:"ts"`
				} `json:"message"`
			}
			if json.Unmarshal(raw, &item) != nil || strings.TrimSpace(item.Type) == "" {
				return false
			}
			if item.Type == "message" && (item.Message == nil || strings.TrimSpace(item.Message.TS) == "") {
				return false
			}
		}
		return true
	case "bookmarks.list":
		if value.Bookmarks == nil {
			return false
		}
		for _, item := range *value.Bookmarks {
			if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Channel) == "" {
				return false
			}
		}
		return true
	case "bookmarks.add", "bookmarks.edit":
		return value.Bookmark != nil && strings.TrimSpace(value.Bookmark.ID) != "" && strings.TrimSpace(value.Bookmark.Channel) != ""
	default:
		return true
	}
}
