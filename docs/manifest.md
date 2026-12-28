---
description: "Generate Slack app manifests for slick’s required OAuth permissions."
---

# slick manifest

**Print** a Slack app manifest you can import into a Slack workspace. slick
does not create Slack apps; it generates the manifest text.

## manifest template

=== "Default"

    Default messaging manifest for user-token auth:

    ```sh
    slick manifest template --preset messaging --type user --name slack-cli --output=human > manifest.json
    ```

=== "YAML output"

    Emit the manifest as YAML:

    ```sh
    slick manifest template --preset messaging --type user --name slack-cli --format yaml --output=human > manifest.yml
    ```

=== "Pin callback port"

    Pin a local OAuth callback port (used by `auth login --oauth-callback-port`):

    ```sh
    slick manifest template --preset messaging --type user --name slack-cli --callback-port 53221 --output=human > manifest.json
    ```

=== "Override scopes"

    Override scopes individually:

    ```sh
    slick manifest template --preset readonly --type user \
      --user-scope channels:history --user-scope groups:history --output=human > manifest.json
    ```

### Flags

??? note "Flags"

    | Flag | Value | Description |
    |------|-------|-------------|
    | `-N`, `--name` | `<NAME>` | App display name, 1–35 characters |
    | `-d`, `--description` | `<TEXT>` | Short app description, up to 140 characters |
    | `-L`, `--long-description` | `<TEXT>` | Long app description, 175–4000 characters when supplied |
    | `-p`, `--preset` | `<PRESET>` | Comma-separated presets and exclusions (default `messaging`) |
    | `-t`, `--type` | `<TYPE>` | Auth shape: user, bot, or both |
    | `-B`, `--background-color` | `<#RGB>` or `<#RRGGBB>` | App background color in hexadecimal |
    | `-S`, `--bot-scope` | `<SCOPE>…` | Override bot OAuth scope |
    | `-U`, `--user-scope` | `<SCOPE>…` | Override user OAuth scope |
    | `-r`, `--redirect-url` | `<URL>…` | OAuth redirect URL |
    | `-C`, `--callback-port` | `<PORT>` | Local OAuth callback port, 1–65535; 0 allocates a free port |
    | `-f`, `--format` | `<FORMAT>` | Output format: json or yaml |

Pass `--callback-port` and slick builds `http://localhost:<port>/callback`.
Without that flag, `SLACK_CLI_CALLBACK_PORT` supplies the port; otherwise slick
allocates a free local port. Port 0 also requests automatic allocation.
An explicit `--redirect-url` takes precedence over both callback-port settings.
Repeat it for up to 1,000 absolute URLs of at most 2,500 characters each.
Use HTTPS or use HTTP with `localhost` or a loopback IP address. Each URL
requires a host and must omit credentials and fragments. An invalid URL
fails validation with exit 4.

Display text is trimmed before validation. Empty descriptions and background
colours are omitted. Invalid display lengths, colours, or selected callback
ports return a validation error (exit 4). These checks run locally without
Slack credentials. Slack still validates the complete manifest when you import
it; local checks do not prove that Slack will accept every supplied setting.

### Presets

Use the same selection for `manifest template --preset` and
[`auth login --scope-preset`](auth.md#oauth-scopes). The default is `messaging`,
which includes direct messages and email lookup.

*   `messaging,search` adds only `search:read` to the default.
*   `messaging,-dms` drops all six `im:*` and `mpim:*` permissions and keeps email lookup.
*   `channels` leaves out both the DM permissions and email lookup.
*   `post,search-only` requests just `chat:write` and `search:read`.

Slick combines the selected presets, removes duplicates, then subtracts every
preset prefixed with `-`. Order does not matter. At least one scope must remain.
Excluding `dms` still leaves any separately requested [workspace search](https://docs.slack.dev/reference/scopes/search.read/)
or [message posting](https://docs.slack.dev/reference/scopes/chat.write/) permissions in place.

#### Workflows

| Preset | Use | OAuth scopes |
|--------|-----|--------------|
| `public-reader` | List public channels and read their history. | `channels:history`, `channels:read` |
| `notifications` | Look up public channels and post without reading history. | `channels:read`, `chat:write` |
| `channels` | Read public and private channels, post, react and look up users. | `channels:history`, `channels:read`, `chat:write`, `groups:history`, `groups:read`, `reactions:read`, `reactions:write`, `users:read` |
| `assistant` | Add workspace search to `channels`. | `channels:history`, `channels:read`, `chat:write`, `groups:history`, `groups:read`, `reactions:read`, `reactions:write`, `search:read`, `users:read` |

#### Tasks

| Preset | Use | OAuth scopes |
|--------|-----|--------------|
| `post` | Send, edit and delete messages by conversation ID. | `chat:write` |
| `dm-send` | Open and send DMs by user ID. | `chat:write`, `im:write`, `mpim:write` |
| `dms` | List, read and open direct and group DMs. Add `post` to send. | `im:history`, `im:read`, `im:write`, `mpim:history`, `mpim:read`, `mpim:write` |
| `reactions` | List, add and remove reactions. | `reactions:read`, `reactions:write` |
| `upload` | Upload files. | `files:write` |
| `search-only` | Search workspace messages. | `search:read` |
| `status` | Set or clear your profile status. | `users.profile:write` |
| `dnd` | Read and manage notification pauses. | `dnd:read`, `dnd:write` |
| `pins` | List, add and remove pins. | `pins:read`, `pins:write` |
| `bookmarks` | List, add, edit and remove bookmarks. | `bookmarks:read`, `bookmarks:write` |

#### Bundles

| Preset | Use | OAuth scopes |
|--------|-----|--------------|
| `readonly` | Read channels, DMs, reactions and users. | `channels:history`, `channels:read`, `groups:history`, `groups:read`, `im:history`, `im:read`, `mpim:history`, `mpim:read`, `reactions:read`, `users:read` |
| `messaging` | Default. Add posting, DM creation, reactions and email lookup to `readonly`. | `channels:history`, `channels:read`, `chat:write`, `groups:history`, `groups:read`, `im:history`, `im:read`, `im:write`, `mpim:history`, `mpim:read`, `mpim:write`, `reactions:read`, `reactions:write`, `users:read`, `users:read.email` |
| `files` | Add file uploads to `messaging`. | `channels:history`, `channels:read`, `chat:write`, `files:write`, `groups:history`, `groups:read`, `im:history`, `im:read`, `im:write`, `mpim:history`, `mpim:read`, `mpim:write`, `reactions:read`, `reactions:write`, `users:read`, `users:read.email` |
| `search` | Add workspace search to `readonly`. | `channels:history`, `channels:read`, `groups:history`, `groups:read`, `im:history`, `im:read`, `mpim:history`, `mpim:read`, `reactions:read`, `search:read`, `users:read` |
| `organize` | Combine `dnd`, `pins` and `bookmarks`. | `bookmarks:read`, `bookmarks:write`, `dnd:read`, `dnd:write`, `pins:read`, `pins:write` |
| `full` | Combine all Slick task scopes. | `bookmarks:read`, `bookmarks:write`, `channels:history`, `channels:read`, `chat:write`, `dnd:read`, `dnd:write`, `files:write`, `groups:history`, `groups:read`, `im:history`, `im:read`, `im:write`, `mpim:history`, `mpim:read`, `mpim:write`, `pins:read`, `pins:write`, `reactions:read`, `reactions:write`, `search:read`, `users.profile:write`, `users:read`, `users:read.email` |

#### Token types and overrides

`--type user` is the normal choice — the CLI acts as you. Use `--type bot`
only when messages should originate from the app's bot user. `--type both`
generates a manifest with both shapes; in that case `search:read` is placed
under user scopes only, since bot tokens cannot use the search API.
`users.profile:write` and `dnd:write` are also excluded from bot scopes.

`--user-scope` replaces the user-token preset scopes for `user` and `both`;
`--bot-scope` replaces the bot-token preset scopes for `bot` and `both`.
Overrides for a token shape outside the selected `--type` are ignored. Repeat
the matching flag for multiple scopes. Slick trims, deduplicates and sorts
custom scope lists. Omit the override to use the preset. Any blank scope,
preset, token type, callback port or redirect URL fails with exit 4.
Bot scope lists omit `search:read` and `users.profile:write`. If filtering leaves
both scope lists empty, JSON and YAML preserve an empty `scopes` object.

### Output

Human output prints the importable manifest directly as JSON (default) or YAML.
`--format yml` is also accepted as an alias for `yaml`.
Use `--output=human` when saving an importable file. Machine output uses the
common result envelope: extract `data.manifest` for JSON or `data.document` for
YAML; compact output has the same payload without the envelope. Pipe it to a
file or your clipboard.

```sh
slick manifest template --preset messaging --type user --name slack-cli --output=human | \
  jq -e '.oauth_config.scopes.user'      # confirm scope shape
```

### Recommended port-pinning workflow

```sh
PORT=$(python3 - <<'PY'
import socket
s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()
PY
)

slick manifest template --preset messaging --type user --name slack-cli \
  --callback-port "$PORT" --output=human > manifest.json

# Import manifest.json in Slack, then:
slick auth login --oauth-callback-port "$PORT"
```

!!! warning "Redirect URL must match"
    The OAuth flow only works when the manifest's redirect URL matches the local
    callback slick is listening on.

## See also

*   [`auth`](auth.md) — once the manifest is imported in Slack.
*   [README](https://github.com/matcra587/slack-cli#readme) for the end-to-end setup.
