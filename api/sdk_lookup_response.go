package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

type lookupIdentity struct {
	ID string `json:"id"`
}

func validSDKLookupResponse(method string, body []byte) bool {
	var response struct {
		Channel  *lookupIdentity  `json:"channel"`
		User     *lookupIdentity  `json:"user"`
		Channels []lookupIdentity `json:"channels"`
		Members  []lookupIdentity `json:"members"`
		Users    []lookupIdentity `json:"users"`
		Profile  *struct{}        `json:"profile"`
		Presence *string          `json:"presence"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	switch method {
	case "conversations.info", "conversations.open":
		return validLookupIdentity(response.Channel)
	case "users.info", "users.lookupByEmail":
		return validLookupIdentity(response.User)
	case "users.info.many":
		return validLookupList(response.Users)
	case "users.profile.get":
		return response.Profile != nil
	case "users.getPresence":
		return response.Presence != nil && strings.TrimSpace(*response.Presence) != ""
	case "conversations.list":
		return validLookupList(response.Channels)
	default:
		return validLookupList(response.Members)
	}
}

func validLookupIdentity(item *lookupIdentity) bool {
	return item != nil && item.ID != "" && !strings.ContainsFunc(item.ID, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

func validLookupList(items []lookupIdentity) bool {
	if items == nil {
		return false
	}
	for _, item := range items {
		if !validLookupIdentity(&item) {
			return false
		}
	}
	return true
}

func sdkMultiUserLookup(req *http.Request) bool {
	if req.GetBody == nil {
		return false
	}
	copy, err := req.GetBody()
	if err != nil || copy == nil {
		return false
	}
	data, err := readSDKBody(copy)
	if err != nil {
		return false
	}
	values, err := url.ParseQuery(string(data))
	return err == nil && values.Has("users") && !values.Has("user")
}
