package slackfixture

import (
	"fmt"
	"slices"
	"testing"

	"github.com/matcra587/slack-cli/internal/slackcatalog"
)

// ProfileScope uses a single example grant in place of the full scope header.
const ProfileScope = `{"ok":false,"error":"missing_scope","needed":"users.profile:read","provided":"users:read"}`

// MissingScope verifies the scenario against the published method scopes.
// Call it during test setup, before starting any HTTP handlers.
func MissingScope(t testing.TB, method, needed string) string {
	t.Helper()
	m, ok := slackcatalog.Lookup(method)
	if needed == "emoji:read" {
		t.Fatal("needed scope is already granted by the fixture")
	}
	if !ok || !slices.Contains(m.Scopes["user"], needed) {
		t.Fatalf("%s does not list %q as a user scope", method, needed)
	}
	return fmt.Sprintf(`{"ok":false,"error":"missing_scope","needed":%q,"provided":"emoji:read"}`, needed)
}

// ChatRejection keeps read-only schedule listing distinct from chat mutations.
func ChatRejection(t testing.TB, method string) string {
	t.Helper()
	if method == "chat.scheduledMessages.list" {
		return `{"ok":false,"error":"invalid_auth"}`
	}
	return MissingScope(t, method, "chat:write")
}
