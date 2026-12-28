package api

import (
	"encoding/json"

	slackgo "github.com/slack-go/slack"
)

func validSDKReactionResponse(body []byte) bool {
	var response struct {
		Type    string          `json:"type"`
		Message json.RawMessage `json:"message"`
		File    json.RawMessage `json:"file"`
		Comment json.RawMessage `json:"comment"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	switch response.Type {
	case "message":
		// Match the SDK's embedded pointer so even a syntactically valid
		// object with no recognized message fields cannot trigger its panic.
		var message struct{ *slackgo.Message }
		return json.Unmarshal(response.Message, &message) == nil && message.Message != nil
	case "file":
		return validJSONObject(response.File)
	case "file_comment":
		return validJSONObject(response.File) && validJSONObject(response.Comment)
	default:
		return false
	}
}

func validJSONObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}
