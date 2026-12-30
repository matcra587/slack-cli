//go:build integration

package integration_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/testutil"
)

func TestBinarySearchPreservesFileNames(t *testing.T) {
	binary := buildSlackBinary(t)
	for _, tc := range []struct{ mode, color string }{
		{"human", "auto"}, {"human", "always"}, {"human", "never"}, {"json", "always"}, {"compact", "always"},
	} {
		t.Run(tc.mode+"/"+tc.color, func(t *testing.T) {
			server := testutil.NewSlackServer(t, map[string]testutil.SlackHandler{
				"search.all": func(req testutil.SlackRequest) testutil.SlackResponse {
					name := "review.txt"
					if req.Form.Get("highlight") == "1" {
						name = "review"
					}
					return testutil.JSONResponse(`{"ok":true,"messages":{"matches":[],"paging":{"page":1,"pages":0}},"files":{"matches":[{"id":"F1","name":"` + name + `","title":"review","url_private":"private-download","url_private_download":"private-copy","external_url":"private-link","unreviewed":"private-metadata"}],"paging":{"page":1,"pages":1}}}`)
				},
			})
			out, diag, err := runSlackBinary(t, binary, writeStatusUserConfig(t), server.BaseURL(), "", "lookup", "messages", "--query=review", "--include-files", "--no-throttle", "--output="+tc.mode, "--color="+tc.color)
			if err != nil || diag != "" || strings.ContainsAny(out, "\ue000\ue001") || strings.Contains(out, "private-") {
				t.Fatalf("unsafe or failed result: %v %q %q", err, out, diag)
			}
			requests := server.Requests("search.all")
			if len(requests) != 1 || requests[0].Form.Has("highlight") || !strings.Contains(out, "review.txt") {
				t.Fatalf("search did not preserve the filename: %q", out)
			}
			if tc.color != "always" && strings.Contains(out, "\x1b") || tc.mode != "human" && !json.Valid([]byte(out)) {
				t.Fatalf("unexpected plain output: %q", out)
			}
		})
	}
}
