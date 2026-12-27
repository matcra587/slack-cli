//go:build integration

package integration_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBinaryHumanFields(t *testing.T) {
	binary := buildSlackBinary(t)
	config := writeStatusUserConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth.test":
			writeJSON(w, `{"ok":true,"team_id":"T123","user_id":"U123"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		name       string
		args, want []string
		deny       string
	}{
		{"switch", []string{"auth", "switch", "default"}, []string{"Workspace switched"}, "authenticated="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, err := runSlackBinary(t, binary, config, server.URL, "", append(tc.args, "--color=never", "--output=human")...)
			if err != nil || stderr != "" || strings.Contains(out, tc.deny) {
				t.Fatalf("stdout %q stderr %q error %v", out, stderr, err)
			}
			for _, field := range tc.want {
				_, rest, ok := strings.Cut(out, field)
				if !ok {
					t.Fatalf("missing %q in %q", field, out)
				}
				out = rest
			}
		})
	}
}
