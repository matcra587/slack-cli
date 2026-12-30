package credentials

import (
	"errors"
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// ValidateEnvironmentURL restricts ambient overrides to Slack and explicit loopback fixtures.
func ValidateEnvironmentURL(value string) error {
	if value == "" {
		return nil
	}
	endpoint, err := APIURL(value)
	if err != nil {
		return err
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Path != "/api/" {
		return errors.New("invalid Slack API endpoint")
	}
	if u.Scheme == "https" && u.Host == "slack.com" {
		return nil
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 || !net.ParseIP(u.Hostname()).IsLoopback() {
		return errors.New("untrusted Slack API endpoint")
	}
	return nil
}

// APIURL validates an endpoint explicitly selected by a Go caller.
func APIURL(value string) (string, error) {
	if value == "" {
		return "https://slack.com/api/", nil
	}
	base, err := BaseURL(value)
	if err != nil {
		return "", err
	}
	return slackAPIURL(base), nil
}

// BaseURL validates an explicit Slack service URL without adding an API path.
func BaseURL(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || strings.TrimSpace(value) != value || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(value, "#") || u.Opaque != "" || u.RawPath != "" {
		return "", errors.New("invalid Slack API URL")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return "", errors.New("slack API URL must use HTTPS; HTTP is allowed only for explicit loopback fixtures")
		}
	}
	if u.Path != "" && u.Path != "/" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
		return "", errors.New("slack API URL contains an invalid path")
	}
	return u.String(), nil
}
