package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/api"
	slackgo "github.com/slack-go/slack"
)

type sdkObservation struct {
	value    any
	headers  []string
	warnings []slackgo.Warning
	request  string
	err      error
}

func observeSDK(t *testing.T, method, body string, guarded bool) sdkObservation {
	t.Helper()
	var got sdkObservation
	calls := 0
	httpClient := &http.Client{Transport: sdkTestRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/api/"+method {
			t.Fatalf("unexpected SDK path %q", r.URL.Path)
		}
		if r.Body != nil {
			payload, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			got.request = string(payload)
		}
		if r.Method != http.MethodPost || r.URL.RawQuery != "" {
			t.Error("expected POST without query parameters")
		}
		resp := sdkRoutingResponse(r, body)
		resp.Header.Set("X-Slack-Req-Id", "request-1")
		return resp, nil
	})}
	options := []slackgo.Option{
		slackgo.OptionOnResponseHeaders(func(path string, h http.Header) {
			got.headers = append(got.headers, path+" "+h.Get("X-Slack-Req-Id"))
		}),
		slackgo.OptionOnWarning(func(path string, _ any, w *slackgo.Warning) {
			if path != method {
				t.Errorf("warning for %s", path)
			}
			got.warnings = append(got.warnings, *w)
		}),
	}
	var client *slackgo.Client
	if guarded {
		client = api.NewSDKClient(fixtureToken, api.SDKOptions{HTTPClient: httpClient, NoThrottle: true}, options...)
	} else {
		client = slackgo.New(fixtureToken, append(options, slackgo.OptionHTTPClient(httpClient))...)
	}
	got.value, got.err = callSDKFixture(t.Context(), client, method)
	if calls != 1 || len(got.headers) > 1 || (len(got.headers) == 1 && got.headers[0] != method+" request-1") {
		t.Fatalf("guarded=%t calls=%d headers=%v", guarded, calls, got.headers)
	}
	return got
}

func callSDKFixture(ctx context.Context, c *slackgo.Client, method string) (any, error) {
	switch method {
	case "admin.roles.listAssignments":
		_, err := c.AdminRolesListAssignments(ctx)
		return nil, err
	case "assistant.search.context":
		_, err := c.SearchAssistantContextContext(ctx, slackgo.AssistantSearchContextParameters{Query: "review"})
		return nil, err
	case "conversations.create":
		return c.CreateConversationContext(ctx, slackgo.CreateConversationParams{ChannelName: "review"})
	case "conversations.join":
		channel, _, _, err := c.JoinConversationContext(ctx, "C123")
		return channel, err
	case "conversations.leave":
		return c.LeaveConversationContext(ctx, "C123")
	case "conversations.members":
		members, _, err := c.GetUsersInConversationContext(ctx, &slackgo.GetUsersInConversationParameters{ChannelID: "C123"})
		return members, err
	case "dialog.open":
		return nil, c.OpenDialogContext(ctx, "trigger", slackgo.Dialog{})
	case "files.comments.delete":
		return nil, c.DeleteFileCommentContext(ctx, "F1", "Fc1")
	case "files.delete":
		return nil, c.DeleteFileContext(ctx, "F1")
	case "files.info":
		file, _, _, err := c.GetFileInfoContext(ctx, "F1", 1, 1)
		return file, err
	case "files.list":
		files, _, err := c.ListFilesContext(ctx, slackgo.ListFilesParameters{})
		return files, err
	case "files.revokePublicURL":
		return c.RevokeFilePublicURLContext(ctx, "F1")
	case "files.sharedPublicURL":
		file, _, _, err := c.ShareFilePublicURLContext(ctx, "F1")
		return file, err
	case "reactions.list":
		items, _, err := c.ListReactionsContext(ctx, slackgo.ListReactionsParameters{})
		return items, err
	case "stars.list":
		items, _, err := c.ListStarsContext(ctx, slackgo.StarsParameters{})
		return items, err
	case "team.accessLogs":
		items, _, err := c.GetAccessLogsContext(ctx, slackgo.AccessLogParameters{})
		return items, err
	case "users.conversations":
		channels, _, err := c.GetConversationsForUserContext(ctx, &slackgo.GetConversationsForUserParameters{UserID: "U1"})
		return channels, err
	case "users.setPresence":
		return nil, c.SetUserPresenceContext(ctx, "auto")
	case "auth.test":
		return c.AuthTestContext(ctx)
	case "conversations.invite":
		return c.InviteUsersToConversationContext(ctx, "C123", "U1", "U2")
	case "conversations.kick":
		return nil, c.KickUserFromConversationContext(ctx, "C123", "U1")
	case "conversations.history", "conversations.replies":
		msgs, more, cursor, err := invokeHistorySDK(ctx, c, method)
		return []any{msgs, more, cursor}, err
	case "reactions.add":
		return nil, c.AddReactionContext(ctx, "rocket", slackgo.NewRefToMessage("C123", "1746284582.000001"))
	case "users.profile.set":
		return nil, c.SetUserCustomStatusContext(ctx, "In review", "", 0)
	default:
		if strings.HasPrefix(method, "chat.") {
			return invokeSDKMessage(ctx, c, method)
		}
		return nil, callLookup(ctx, c, method)
	}
}

func TestSDKCompatibility(t *testing.T) {
	for _, method := range []string{
		"auth.test", "conversations.invite", "conversations.kick", "conversations.history", "conversations.replies",
		"conversations.open", "conversations.info", "conversations.list", "users.info", "users.lookupByEmail", "users.getPresence", "users.list",
		"chat.postMessage", "chat.update", "chat.delete", "chat.scheduleMessage", "chat.scheduledMessages.list", "chat.deleteScheduledMessage",
		"reactions.add", "users.profile.set",
		"admin.roles.listAssignments", "assistant.search.context", "conversations.create", "conversations.join", "conversations.leave", "conversations.members",
		"dialog.open", "files.comments.delete", "files.delete", "files.info", "files.list", "files.revokePublicURL", "files.sharedPublicURL",
		"reactions.list", "stars.list", "team.accessLogs", "users.conversations", "users.setPresence",
	} {
		t.Run(method+"/scope", func(t *testing.T) {
			compareSDK(t, method, `{"ok":false,"error":"missing_scope","needed":"chat:write","provided":"emoji:read","warning":"missing_charset"}`, "missing_scope")
		})
		t.Run(method+"/metadata", func(t *testing.T) {
			compareSDK(t, method, `{"ok":false,"error":"missing_scope","needed":"chat:write","provided":"emoji:read","response_metadata":{"messages":["permission required"],"warnings":["charset"]}}`, "missing_scope")
		})
		t.Run(method+"/ambiguous", func(t *testing.T) {
			got := observeSDK(t, method, `{"ok":false,"ok":true,"warning":"synthetic-private"}`, true)
			if got.err == nil || len(got.headers) != 0 || len(got.warnings) != 0 || strings.Contains(got.err.Error(), "synthetic-private") {
				t.Error("ambiguous acknowledgement accepted or forwarded to the SDK")
			}
			if _, ok := errors.AsType[slackgo.SlackErrorResponse](got.err); ok {
				t.Error("ambiguous acknowledgement reported a confirmed rejection")
			}
		})
		if strings.HasPrefix(method, "chat.") {
			t.Run(method+"/success", func(t *testing.T) {
				compareSDK(t, method, sdkMessageSuccess(method), "")
			})
		}
	}
	t.Run("conversations.invite/partial", func(t *testing.T) {
		compareSDK(t, "conversations.invite", `{"ok":false,"error":"failed_for_some_users","channel":{"id":"C123"},"errors":[{"user":"U2","ok":false,"error":"user_not_found"}]}`, "failed_for_some_users")
	})
}

func compareSDK(t *testing.T, method, body, code string) {
	t.Helper()
	native := observeSDK(t, method, body, false)
	got := observeSDK(t, method, body, true)
	if got.request != native.request {
		t.Error("SDK request changed")
	}
	if !slices.Equal(got.headers, native.headers) {
		t.Errorf("headers=%v, want %v", got.headers, native.headers)
	}
	if !reflect.DeepEqual(got.value, native.value) {
		t.Error("SDK result changed")
	}
	if !reflect.DeepEqual(got.warnings, native.warnings) {
		t.Errorf("warnings=%v, want %v", got.warnings, native.warnings)
	}
	if code == "" {
		if native.err != nil || got.err != nil {
			t.Errorf("success rejected: SDK=%v Slick=%v", native.err, got.err)
		}
		return
	}
	want, ok := errors.AsType[slackgo.SlackErrorResponse](native.err)
	if !ok {
		t.Fatalf("expected a native Slack error, got %T", native.err)
	}
	if method == "dialog.open" {
		// The SDK appends diagnostic messages to the error code.
		want.Err, _, _ = strings.Cut(want.Err, "\n")
	}
	// Some SDK response types shadow SlackResponse.ResponseMetadata.
	var wire slackgo.SlackResponse
	if err := json.Unmarshal([]byte(body), &wire); err != nil {
		t.Fatal(err)
	}
	want.ResponseMetadata = wire.ResponseMetadata
	rejection, ok := errors.AsType[slackgo.SlackErrorResponse](got.err)
	if !ok || rejection.Err != code || !reflect.DeepEqual(rejection, want) {
		t.Error("lost Slack error code, scope or diagnostic details")
	}
}
