package manifest

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var manifestColorRE = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func validateRedirectURLs(redirects []string) error {
	if len(redirects) > 1000 {
		return errors.New("use at most 1000 redirect URLs")
	}
	for _, value := range redirects {
		if utf8.RuneCountInString(value) > 2500 {
			return errors.New("redirect-url must contain at most 2500 characters")
		}
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(value, "# \\") {
			return errors.New("redirect-url must be an absolute web URL without credentials or a fragment")
		}
		loopbackHTTP := u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback())
		if u.Scheme != "https" && !loopbackHTTP {
			return errors.New("redirect-url must use HTTPS or loopback HTTP")
		}
		if u.Port() != "" || strings.HasSuffix(u.Host, ":") {
			port, err := strconv.ParseUint(u.Port(), 10, 16)
			if err != nil || port == 0 {
				return errors.New("redirect-url port must be between 1 and 65535")
			}
		}
	}
	return nil
}

func validateTemplateDisplay(opts templateOptions) error {
	for _, field := range []struct {
		name, value string
		min, max    int
	}{
		{"name", opts.Name, 1, 35},
		{"description", opts.Description, 0, 140},
		{"long-description", opts.LongDescription, 175, 4000},
	} {
		value := strings.TrimSpace(field.value)
		if value == "" {
			continue
		}
		count := utf8.RuneCountInString(value)
		if count < field.min || count > field.max {
			return fmt.Errorf("%s must contain between %d and %d characters", field.name, field.min, field.max)
		}
	}
	color := strings.TrimSpace(opts.BackgroundColor)
	if color != "" && !manifestColorRE.MatchString(color) {
		return errors.New("background-color must be #RGB or #RRGGBB hexadecimal")
	}
	return nil
}
