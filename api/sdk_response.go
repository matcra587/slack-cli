package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/matcra587/slack-cli/internal/slackresponse"
	slackgo "github.com/slack-go/slack"
)

func guardSDKResponse(req *http.Request, method string, response *http.Response) (*http.Response, error) {
	if response == nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		return response, nil
	}
	if response.Body == nil {
		return nil, errors.New("slack returned an empty response")
	}
	body, err := readSDKBody(response.Body)
	if err != nil {
		if cause := req.Context().Err(); cause != nil {
			return nil, cause
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		return nil, errors.New("slack returned an incomplete or oversized response")
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	if err := slackresponse.Check(body); err != nil {
		rejection, ok := errors.AsType[slackgo.SlackErrorResponse](err)
		if !ok {
			return nil, err
		}
		// Let the SDK deliver warnings and partial results unless its decoder
		// would discard the structured error.
		if sdkLosesRejection(method, rejection.ResponseMetadata) {
			response.Body = io.NopCloser(sdkRejectionBody{rejection})
		}
		return response, nil
	}
	if method == "auth.test" {
		var auth slackgo.AuthTestResponse
		if json.Unmarshal(body, &auth) != nil {
			return nil, errors.New("slack returned an invalid authentication response")
		}
		if strings.TrimSpace(auth.TeamID) == "" && strings.TrimSpace(auth.UserID) == "" &&
			strings.TrimSpace(auth.EnterpriseID) == "" && strings.TrimSpace(auth.BotID) == "" {
			return nil, slackresponse.ErrMissingIdentity
		}
	}
	if !validSDKResult(req, method, body) {
		return nil, errors.New("slack returned an invalid response")
	}
	return response, nil
}

func sdkLosesRejection(method string, metadata slackgo.ResponseMetadata) bool {
	switch method {
	case "pins.list":
		// ListPinsContext converts the rejection to a plain error.
		return true
	case "admin.roles.listAssignments", "assistant.search.context", "chat.scheduledMessages.list",
		"conversations.create", "conversations.history", "conversations.info", "conversations.join",
		"conversations.leave", "conversations.list", "conversations.members", "conversations.replies",
		"dialog.open", "files.comments.delete", "files.delete", "files.info", "files.list",
		"files.revokePublicURL", "files.sharedPublicURL", "reactions.list", "stars.list", "team.accessLogs",
		"users.conversations", "users.getPresence", "users.info", "users.list", "users.lookupByEmail",
		"users.profile.set", "users.setPresence":
		// These response types shadow SlackResponse.ResponseMetadata.
		return metadata.Cursor != "" || metadata.Messages != nil || metadata.Warnings != nil
	}
	return false
}

type sdkRejectionBody struct{ err slackgo.SlackErrorResponse }

func (b sdkRejectionBody) Read([]byte) (int, error) { return 0, b.err }

func validSDKResult(req *http.Request, method string, body []byte) bool {
	switch method {
	case "auth.revoke":
		var result struct {
			Revoked *bool `json:"revoked"`
		}
		return json.Unmarshal(body, &result) == nil && result.Revoked != nil
	case "reactions.get":
		return validSDKReactionResponse(body)
	case "files.getUploadURLExternal", "files.completeUploadExternal", "files.info":
		return validSDKUploadResponse(method, body)
	case "chat.postMessage", "chat.scheduleMessage", "chat.scheduledMessages.list", "chat.getPermalink":
		return validSDKMessageResponse(req.Context(), method, body)
	case "conversations.history", "conversations.replies":
		return validSDKHistoryResponse(req.Context(), body)
	case "dnd.info", "dnd.teamInfo", "dnd.setSnooze", "dnd.endSnooze", "pins.list", "bookmarks.add", "bookmarks.edit", "bookmarks.list":
		return validSDKOrganizationResponse(method, body)
	case "conversations.info", "conversations.open", "conversations.list", "users.info", "users.lookupByEmail", "users.list", "users.getPresence", "users.profile.get":
		if method == "users.info" && sdkMultiUserLookup(req) {
			method = "users.info.many"
		}
		return validSDKLookupResponse(method, body)
	case "search.messages", "search.files", "search.all":
		return validSDKSearchResponse(method, body)
	default:
		return true
	}
}
