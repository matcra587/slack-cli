//go:build integration

package integration_test

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestBinaryMalformedFlagPrivacy(t *testing.T) {
	binary := buildSlackBinary(t)
	path := writePipeConfig(t)
	for _, args := range [][]string{
		{"--output=json", "-ZprivateSentinel"},
		{"--output=json", "--wrong=privateSentinel"},
		{"--output=json", "-IprivateSentinel"},
		{"--output=json", "--message", "--output=human", "cache", "users"},
		{"-ojson", "-m", "--output=human", "--bad", "message", "send"},
		{"--output=json", "--wrong=privateSentinel", "--", "-ohuman"},
	} {
		out, diag, err := runSlackBinary(t, binary, path, "http://127.0.0.1:1", "", args...)
		var exit *exec.ExitError
		var envelope struct {
			OK     bool
			Errors []struct {
				Message  string
				ExitCode int `json:"exit_code"`
			}
		}
		if !errors.As(err, &exit) || exit.ExitCode() != 4 || diag != "" ||
			json.Unmarshal([]byte(out), &envelope) != nil || envelope.OK || len(envelope.Errors) != 1 ||
			envelope.Errors[0].ExitCode != 4 || envelope.Errors[0].Message == "" || strings.Contains(out, "privateSentinel") {
			t.Errorf("invalid parse failure for %q, exit %v", args, err)
		}
	}
}

func TestBinaryHumanFlagPrivacy(t *testing.T) {
	binary := buildSlackBinary(t)
	path := writePipeConfig(t)
	for _, arg := range []string{"-ZprivateSentinel", "--bad\x1b[73m\r\n\u202e=privateSentinel", "--timeout=privateSentinel"} {
		out, diag, err := runSlackBinary(t, binary, path, "http://127.0.0.1:1", "", "--output=human", "--color=never", arg)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 4 || out != "" || diag == "" || strings.Contains(diag, "privateSentinel") || strings.ContainsAny(strings.TrimSuffix(diag, "\n"), "\x1b\r\n\u202e") {
			t.Errorf("unsafe human parse failure for %q", arg)
		}
	}
}
