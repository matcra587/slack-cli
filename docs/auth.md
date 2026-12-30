---
description: "Connect slick to Slack with OAuth, manage credentials, and check authentication."
---

# slick auth

**Manage** Slack authentication. Login validates a token with the Slack API
and stores a structured credential in the local keychain. Config holds its
credential reference. Raw Slack tokens with known prefixes, including
rotating, refresh, app, and workflow tokens, are rejected when loading or saving
config. Validation errors
do not repeat the token value. A rejected credential value leaves the prior config intact;
repair an existing plaintext value by replacing it with a credential reference.

If result output fails after a local auth change is saved, slick exits 8.
The change remains applied. Check the saved profile or auth status before
retrying; slick does not repeat the operation or roll back saved credentials
because output failed.

## auth login

Token imports accept bot and user access tokens, including rotating `xoxe.`
forms. An imported access token has no refresh token and expires on Slack’s
schedule. Use browser OAuth to retain refresh support. Token files and stdin
are limited to 64 KiB.

Leave `SLACK_CLI_BASE_URL` unset for normal use. The CLI accepts Slack’s
HTTPS API or a numeric loopback address with an explicit port for tests.
Use synthetic credentials with a local test server.

Create or replace a workspace profile.

Login saves only reviewed auth fields and a credential reference in config.
It reads the previous keychain value before writing, including with `--force`.
If that read fails, nothing is overwritten. Failed credential writes, or config
saves that fail before replacing the file, trigger a restore of the previous
credential or removal of a new entry.
If restoration also fails, the error includes
`details.credential_restore_failed: true`; check the keychain entry before
retrying. The previous config remains intact when replacement did not occur.

If the file was replaced but its directory could not be synced, login keeps the
new credential paired with the new profile and returns exit 5. Machine errors
include `config_published: true` and `durability_confirmed: false` in
`errors[].details`. The file is in place, but its survival across a crash is
unconfirmed. Inspect the saved profile before retrying.

Replacing an existing managed keychain entry requires `--force`, even if its
profile has been removed. Replacing an env, 1Password, or differently named
keychain reference also requires `--force`. Login leaves that old source intact. The forced login
saves the new credential in the profile's managed keychain entry and updates
the reference. If the profile already uses its managed entry and that entry
is missing, login can restore authentication without `--force`.

An existing malformed config must be repaired before logging in. Login does
not replace it with a new config.

Supply the local profile name with `--workspace-name <NAME>` or omit that
flag to use `--workspace <NAME>`. On a TTY, omitting both opens the
interactive form. Blank profile names, team IDs, token sources, authentication
methods, OAuth redirects, callback ports and scope presets fail with exit 4.

Use exactly one token source with `--method token`. OAuth client, redirect,
and callback-port flags require `--method oauth`; token source flags cannot
be used with OAuth. Choose either `--oauth-redirect-url` or
`--oauth-callback-port`, not both. Invalid combinations fail before reading
tokens or starting a browser. Callback ports range from 0 through 65535;
0 asks the OS to choose a port. Redirect URLs must use local HTTP, include
a port, and have no user credentials or fragment.

The callback accepts GET requests with the state from the current login.
Requests with missing, mismatched, or duplicate state values are rejected
without ending the login. Missing or ambiguous code/error fields are also
rejected, so a later valid callback can still complete the flow. A valid
authorization denial ends the login without exchanging a code or saving
credentials. Callback pages and terminal errors do not repeat the remote
error text.

`--dry-run` or `-n` checks the option shape and previews the canonical profile
name. It does not read token sources or the keychain, open a listener or
browser, call Slack, or change files. The result includes `dry_run: true`
and `authenticated: false`; a preview does not validate credentials or
promise that a real login will succeed. Provide the profile name for a
preview, including on a TTY.

For token mode, slick calls Slack's `auth.test` after validating the
token and fills in `team_id` and `team_name` from the response.
Login fails if `--team-id` conflicts with the ID Slack returns. Use
`--team-name` to choose a local display name.

=== "Interactive"

    TTY only; prompts for workspace name, method, and whatever else is missing:

    ```sh
    slick auth login
    ```

=== "OAuth"

    Fully scripted. `--workspace-name` and `--oauth-client-id` are required, and `--oauth-callback-port` must match the redirect URL in your manifest:

    ```sh
    slick auth login --workspace-name default --method oauth \
        --oauth-client-id 1234567890.0987654321 \
        --oauth-callback-port 53221
    ```

=== "Token · stdin"

    The token never appears in argv, and slick derives the workspace identity from `auth.test`:

    ```sh
    printf '%s\n' "$SLACK_TOKEN" | slick auth login \
        --workspace-name default --method token --token-stdin
    ```

=== "Token · file"

    Read the token from a file; path expansion is supported:

    ```sh
    slick auth login --workspace-name default --method token \
        --token-file ~/.slack-token
    ```

=== "Token · env"

    Pass the name of an environment variable, not its value:

    ```sh
    slick auth login --workspace-name default --method token \
        --token-env SLACK_TOKEN
    ```

### Output

=== "Human"

    Human (success — same shape for OAuth and token-mode logins; both end with a
    single `Login complete` event on stdout):

    ```text
    Login complete workspace=default team_id=T123ABC456 team_name="Example Inc" token_type=user authenticated=true
    ```

    Human (token env var unset or empty — validation error):

    ```text
    ERR token environment variable is unset or empty type=validation_error exit_code=4
    ```

=== "JSON"

    JSON envelope on a successful login (`auth.login`):

    ```json
    {
      "ok": true,
      "meta": {"exit_code": 0, "command": "auth.login", "workspace": "default", "timestamp": "2026-05-26T03:00:56Z", "request_id": "337f5bd1-a5f2-4bb8-8da5-510cb801f62d"},
      "data": {
        "workspace": "default",
        "authenticated": true,
        "token_type": "user",
        "team_id": "T123ABC456",
        "team_name": "Example Inc"
      },
      "errors": []
    }
    ```

Token validation uses the shared Slack error codes: invalid credentials or
permissions exit 1; rate limits exit 3; malformed responses, server failures,
and transport failures exit 5; cancellation exits 6 and request timeouts exit 7.
These failures leave the previous config and saved credential intact. Debug
output uses safe SDK summaries and does not include request or response payloads.

### Flags

??? note "Flags"

    | Flag | Value | Description |
    |------|-------|-------------|
    | `--workspace-name` | `<NAME>` | Local profile name. Hidden in --help. Falls back to the global --workspace value when omitted. |
    | `-s`, `--token-stdin` | | Read Slack token from stdin |
    | `-f`, `--token-file` | `<FILE>` | Read Slack token from file |
    | `-e`, `--token-env` | `<VAR>` | Read Slack token from named environment variable |
    | `-T`, `--team-id` | `<ID>` | Expected Slack workspace ID |
    | `-N`, `--team-name` | `<NAME>` | Slack workspace display name (overrides auth.test) |
    | `-m`, `--method` | `<METHOD>` | Auth mechanism: oauth or token (default: token) |
    | `-C`, `--oauth-client-id` | `<ID>` | Slack OAuth client ID |
    | `-r`, `--oauth-redirect-url` | `<URL>` | Slack OAuth redirect URL configured on the app |
    | `-p`, `--oauth-callback-port` | `<PORT>` | Local OAuth callback port; 0 for OS-assigned |
    | `-P`, `--scope-preset` | `<PRESET,…>` | Combine presets and subtract exclusions (default `messaging`) |
    | `-S`, `--scope`, `--scopes` | `<SCOPE,…>` | Request an exact list of OAuth user scopes. Repeatable. |
    | `-F`, `--force` | | Overwrite an existing authenticated profile |

The profile-name resolution order is: `--workspace-name` flag, then the
global `--workspace` flag value, then the TTY interactive form. After
those, slick errors with `workspace-name is required` if it still
doesn't have one.

### OAuth scopes

Configure matching **user scopes** in your Slack app and log in with the same
[presets](manifest.md#presets). The default `messaging` includes DMs and email
lookup. Use `channels` to omit both, or `messaging,-dms` to keep email lookup.

For messaging and search without file uploads or profile changes, generate
and import this manifest, then sign in.

```sh
slick manifest template --preset messaging,search --callback-port 53221 \
  --output=human > manifest.json
slick auth login --workspace work --method oauth --oauth-client-id "$SLACK_CLIENT_ID" \
  --oauth-callback-port 53221 --scope-preset messaging,search
```

To request just two permissions, replace `--scope-preset messaging,search` with
`--scope chat:write,search:read`. Repeating `--scope` works too. Slick removes
duplicates. Both flags require `--method oauth` and cannot be used together.

Shell completion suggests names from the built-in [Slack scope index](https://docs.slack.dev/reference/scopes/).
It works offline, including after a comma. Slack determines which scopes your
app can request for a user token. [Slack adds grants across installations](https://docs.slack.dev/authentication/installing-with-oauth/).
To remove previously granted permissions, revoke the old token before authorizing again.

When Slack reports the selected user token’s scopes, slick compares them with
the request. If they differ, login still succeeds. Human output warns on stderr
with counts of additional and missing permissions. JSON includes
`data.scope_mismatch` and compact output includes `scope_mismatch`, for example
`{"extra": 7, "missing": 0}`. Exact matches and responses without user scope
information omit this field. The comparison uses the OAuth exchange response
and ignores scopes for a separate bot token.

For a missing scope, check the app configuration and repeat your OAuth request
with the full set of user scopes you need. For example, if you requested
`users:read` and need profile details, use
`--scope users:read,users.profile:read` with your original login options.
For a conversation, choose the permission for its type. To keep a separate
login, use a new `--workspace` name and select it explicitly on later commands.
Slack may grant overlapping permissions to both profiles.

### OAuth flow

Slick requests user scopes through a localhost callback. Use the
[bot installation path](manifest.md#token-types-and-overrides) for bot access.
With [rotation](https://docs.slack.dev/authentication/using-token-rotation/),
access tokens last 12 hours. For [PKCE apps](https://docs.slack.dev/authentication/using-pkce/),
each refresh token expires after 30 days. Successful refresh replaces it.
If a profile sits unused until its refresh token expires, repeat browser login
with the original workspace, client ID, callback port and scopes. Use `--force`
to replace an existing credential once you have checked the profile name.

In human terminal sessions, supporting terminals show sign-in progress and
the wait for Slack approval in their status area. Status reports use stderr;
JSON, compact, and redirected output omit them. Cancellation returns the
status to idle, and completion is reported after credentials and config are saved.

OAuth exchange and saved-token refresh reject redirects by default. Replies
need an explicit, consistent acknowledgement, a nonempty token without
whitespace, and valid whole-second expiry values. Negative, null or
unrepresentable expiry values are rejected. Responses are limited to 8 MiB.
Rejected refresh replies leave the saved credential intact. Commands sharing
a local cache directory take turns refreshing the same keychain entry. Each
waits up to 30 seconds for the lock and checks for an updated token before
contacting Slack.

1.  slick opens the Slack authorize URL in the default browser and listens on
   the configured local port.
2.  The Slack consent screen redirects back to `http://localhost:<port>/callback`.
3.  slick exchanges the code for a token, stores it in the keychain, and
   writes a `token_ref` to the config TOML.

```mermaid
sequenceDiagram
    actor User
    participant S as slick
    participant B as Browser
    participant Slack
    participant K as Keychain

    User->>S: slick auth login --method oauth
    S->>B: Open Slack authorize URL
    Note right of S: Listening on<br>localhost callback port
    User->>B: Approve consent
    B->>Slack: Authorize
    Slack-->>S: Redirect to /callback<br>with code
    S->>Slack: Exchange code for token
    Slack-->>S: Access token
    S->>K: Store credential
    Note right of S: Write token_ref<br>to config TOML
    S-->>User: Login complete
```

During the wait, a spinner displays the authorize URL on stderr so you can
copy it if the browser launch fails. ++ctrl+c++ cancels the wait. The default
OAuth-wait budget is two minutes (`OAuthTimeout`); the token-exchange POST
gets its own fresh `--timeout` budget after a valid callback. Browser approval
can take longer than `--timeout`. Caller cancellation and caller deadlines
still apply throughout login, including the exchange and local save.

Browser-wait expiry remains an auth failure (exit 1), with `redirect_url` in
the error details. An exchange timeout or caller deadline exits 7; cancellation
exits 6. Rate limits exit 3 and permission failures exit 1. Slack validation
errors such as `invalid_arguments` exit 4. Malformed responses, server failures,
and transport failures exit 5. These failures do not save a new credential or change the
previous config. An occupied callback port exits 5 and includes
`callback_address`, without copying the underlying network error.

Known OAuth client, code, verifier, redirect, and PKCE setup errors remain auth
failures (exit 1). The error keeps Slack's defined code so you can correct the
setup or repeat browser approval. Unknown response text remains redacted.

### Common errors

| Error | Cause | Fix |
|-------|-------|-----|
| `workspace profile is already authenticated; rerun with --force to overwrite auth fields` | The profile uses another credential reference, or its managed keychain credential exists. | Pass `--force` to replace it. A missing managed keychain entry can be restored without `--force`. |
| `oauth flow timed out waiting redirect_url=…` | The OAuth window stayed open longer than `OAuthTimeout` (default 2m). | Re-run; consider raising `OAuthTimeout` if your IdP redirect is slow. |
| `invalid_auth` / `token_revoked` | Token is bad or has been revoked on Slack's side. | Re-run `auth login`. |

## auth status

Check every configured profile in name order. A missing or invalid credential
is reported in that profile’s result; the completed check still exits 0.
Cancellation exits 6 and a timeout exits 7, without a partial success result.
Provider and transport diagnostics are redacted. Known Slack error codes,
such as `invalid_auth`, remain visible.

With no profiles, JSON and compact output contain `workspaces: []`. Human
output says `No workspace profiles configured`. This command takes no
positional arguments and does not change your configuration.

Show auth state for every configured workspace. When the profile has a team
ID, a missing or different ID from `auth.test` gives `workspace_mismatch`.
Slack writes that check this identity stop before making the change.

*   `Authenticated` (bold green) — credentials valid; `authenticated=true`.
*   `Authentication invalid` (red) — credentials exist but Slack rejected them.
*   `Credentials missing` (red) — workspace metadata exists; no credential in
  the keychain.

```sh
slick auth status
```

=== "Human"

    Human output:

    ```text
    Authenticated workspace=default team_id=T123ABC456 team_name="Example Inc" token_type=user authenticated=true
    ```

=== "JSON"

    JSON data excerpt (authenticated profile):

    ```json
    {
      "data": {
        "workspaces": [
          {
            "workspace": "default",
            "authenticated": true,
            "token_type": "user",
            "team_id": "T123ABC456",
            "team_name": "Example Inc",
            "validation_state": "valid"
          }
        ]
      }
    }
    ```

    JSON data excerpt (a configured credential was removed outside slick).
    Workspace metadata is still present, but `validation_state` is `missing`
    and `authenticated` is `false`:

    ```json
    {
      "data": {
        "workspaces": [
          {
            "workspace": "default",
            "authenticated": false,
            "token_type": "user",
            "team_id": "T123ABC456",
            "team_name": "Example Inc",
            "validation_state": "missing"
          }
        ]
      }
    }
    ```

## auth switch

Change the default workspace used when `--workspace` is omitted.

```sh
slick auth switch <workspace>
```

Names match without regard to case; the stored spelling is preserved.
Whitespace in the argument is trimmed; `--debug` logs the trim. Switching
is local and does not read credentials or call Slack.

Use `--dry-run` or `-n` to preview the canonical target without changing the
config. Preview results include `dry_run: true`. A save failure before file
replacement leaves the previous default and all profile settings intact. If
replacement succeeded but directory sync failed, the new default stays applied
and the error reports `config_published: true` with
`durability_confirmed: false`. Cancellation exits 6;
timeouts exit 7. Result metadata names the selected target.

### Output

=== "Human"

    Human:

    ```text
    Workspace switched workspace=default
    ```

=== "JSON"

    JSON data excerpt (`auth.switch`). Switching selects a profile without
    validating its credentials. The receipt includes `authenticated: false`;
    use `auth status` to check authentication.

    ```json
    {
      "data": {
        "workspace": "default",
        "authenticated": false
      }
    }
    ```

## auth logout

Names match without regard to case. `--dry-run` or `-n` previews the local
logout without reading credentials, calling Slack, or changing files.

Logout first saves the config change. If that fails before file replacement,
the previous config and credentials stay intact. If replacement succeeded but
directory sync failed, the local config change stays applied. The exit-5 error
reports `config_published: true`, `durability_confirmed: false`, and
`credential_cleanup_attempted: false`; revocation and keychain deletion have
not run. Inspect the config and remaining credential before retrying.

Profiles keep their preferences,
including an explicit attribution setting of either `true` or `false`.
A profile with no remaining preferences is removed. Removing the default
selects the first remaining profile in name order; removing the last
profile removes the config file.

After saving, slick clears cached users and channels. For a profile using its
own managed keychain entry, slick tries to revoke the saved token and delete
that entry. Temporary token overrides, environment references, 1Password
secrets and keychain entries owned by another profile are left alone.
`--keep-token` skips both revocation and deletion.

Check `revoked` and `credential_deleted` in JSON output to confirm each step.
If revocation or deletion fails, slick warns on stderr and continues local
logout. A token may still be active if Slack did not confirm revocation.

```sh
slick auth logout <workspace>
slick auth logout default --keep-token
```

### Flags

??? note "Flags"

    | Flag | Value | Description |
    |------|-------|-------------|
    | `-K`, `--keep-token` | | Skip token revocation and local credential deletion; only removes the workspace auth fields from config |

`--keep-token` emits an Info-level notice on stderr explaining that the token
remains active in the workspace until manually revoked or it expires.

### Output

=== "Human"

    Human (destructive logout — revokes via the Slack API, deletes the keychain entry):

    ```text
    Logout complete workspace=default authenticated=false
    ```

    Human (`--keep-token`). The first line is the Info-level notice on stderr;
    the second is the result event on stdout:

    ```text
    INF --keep-token preserves the credential in keychain; the token is still valid on Slack's side until manually revoked or it naturally expires workspace=default
    Logout complete workspace=default authenticated=false
    ```

=== "JSON"

    JSON data excerpt after successful revocation and keychain deletion

    ```json
    {
      "data": {
        "workspace": "default",
        "authenticated": false,
        "revoked": true,
        "credential_deleted": true
      }
    }
    ```

!!! note "Retained credentials do not sign you back in"
    `--keep-token` leaves the credential in keychain but removes its reference
    from the profile. Later commands do not automatically discover that entry.
    Authenticate again to restore the reference. An explicit token environment
    override can still authenticate the profile; it is independent of the
    removed reference.

## See also

*   [Manifest](manifest.md) — generate a Slack app manifest that matches the
  scopes you want.
*   [Config](config.md) — workspace preferences (default channel, attribution).
*   [Workspace](workspace.md) — list configured profiles.
*   Slack API methods: [`auth.test`](https://docs.slack.dev/reference/methods/auth.test/),
  [`oauth.v2.access`](https://docs.slack.dev/reference/methods/oauth.v2.access/),
  [`auth.revoke`](https://docs.slack.dev/reference/methods/auth.revoke/).
