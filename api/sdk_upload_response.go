package api

import (
	"encoding/json"
	"net/url"
)

func validSDKUploadResponse(method string, body []byte) bool {
	var response struct {
		FileID    string `json:"file_id"`
		UploadURL string `json:"upload_url"`
		File      *struct {
			ID string `json:"id"`
		} `json:"file"`
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	switch method {
	case "files.getUploadURLExternal":
		target, err := url.Parse(response.UploadURL)
		return err == nil && (target.Scheme == "https" || target.Scheme == "http") && target.Host != "" && validSDKFileID(response.FileID)
	case "files.info":
		return response.File != nil && validSDKFileID(response.File.ID)
	default:
		if len(response.Files) == 0 {
			return false
		}
		for _, file := range response.Files {
			if !validSDKFileID(file.ID) {
				return false
			}
		}
		return true
	}
}

func validSDKFileID(id string) bool {
	if len(id) < 2 || id[0] != 'F' {
		return false
	}
	for _, c := range id[1:] {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
