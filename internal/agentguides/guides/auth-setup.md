---
slug: auth-setup
title: "Check the current profile, authenticate or generate a manifest"
description: "Verify a signed-in profile with slick auth status, set up a profile, choose OAuth scopes or recover from missing permissions and unexpected grants."
when_to_use: "Check whether the current profile is valid, authenticate a profile or diagnose a scope mismatch."
commands: ["slick manifest template", "slick auth login", "slick auth status"]
aliases: ["auth_setup"]
---

## Decide

Check `slick auth status --output=json` first. Match the requested profile
in `data.workspaces[]` and check `validation_state`. A successful command can
still report an invalid profile.

*   On a terminal, `slick auth login` opens a form. For automation, specify `--workspace <profile>` and an OAuth configuration or one token source.
*   Choose `--type user` to act as the user or `--type bot` for the app identity when generating the manifest.
*   Match manifest `--preset` to OAuth `--scope-preset`. The default `messaging` includes DMs and email lookup. Use `channels` to omit both. Combine presets with `messaging,search` or exclude permissions with `messaging,-dms`. Exclusions apply last.
*   For individual permissions, request `--scope chat:write,search:read` and configure both user scopes in the app.

Slack can retain earlier grants for the same user and app. A smaller request
or a new local profile does not guarantee fewer permissions.

## Run

*   Manifest: `slick manifest template --preset messaging --type user --name <app-name>` (swap `--preset` for a different scope footprint)
*   OAuth login (browser, PKCE): `slick auth login --workspace <profile> --method oauth --oauth-client-id <id> --oauth-callback-port <port> --output=json`
*   Token login (no token in argv): pipe via `--token-stdin`, point at `--token-file <path>`, or pass an env var name (NOT its value) with `--token-env <VAR>`

### Behavior

*   Login accepts exactly one token source in token mode. OAuth-only options require `--method oauth`, which rejects token source flags. Choose a redirect URL or a callback port, not both. Login `--dry-run` validates option shape and returns a profile plan without reading credentials, opening a listener/browser, calling Slack or changing files; it does not authenticate.

*   Login snapshots the previous keychain credential even with `--force`. Failed writes or config saves restore it, or remove a new entry. If restoring the credential fails, the error includes `details.credential_restore_failed: true`; inspect the keychain before retrying. Config is published only after saving, and malformed existing config is preserved.

*   `auth logout <profile>` preserves profile preferences and saves the config before revoking or deleting credentials. A failed save leaves prior state intact. `--dry-run` previews without credential access or changes; `--keep-token` skips revocation and keychain deletion. Cleanup failures warn on stderr and may leave an active token or stored credential.

*   `auth switch <profile>` changes the local default without calling Slack or reading credentials. Names match without regard to case and results use the stored spelling. `--dry-run` previews the target; failed saves preserve the previous default and profile settings.

*   `auth status` checks all profiles in name order. Missing or invalid credentials are per-profile results with exit 0; cancellation and timeouts stop the command with exit 6 or 7 and no partial success result. An empty profile list is `[]`. Provider and transport details are redacted; safe Slack error codes remain visible.

*   Credentials live in OS keychain or a configured secret backend (e.g. `op://...`). Never put plaintext `xox*` tokens in TOML, argv, stdout, stderr, or logs.
*   Runtime override: `SLACK_CLI_TOKEN_<PROFILE>` beats `SLACK_CLI_TOKEN` and the configured secret reference for that profile. Profile-suffix uppercased with non-alphanumeric → `_`. If two profiles share an active override, unset it and use separate saved credentials. Check for a global override too.

## Save

For OAuth login with `--output=json`, keep `data.workspace` and check
`data.scope_mismatch`. Its `extra` and `missing` counts describe the grant,
even when login succeeds. Slick omits this field for an exact match or
when Slack omits scope information. Compact output uses `scope_mismatch`.

If the task requires restricted access, verify the actual grant before
proceeding. An absent warning alone cannot establish least privilege.

## Preconditions

*   Profile names use Unicode case matching (`Default`/`default`, `s`/`ſ`, and `σ`/`ς` collide). A config with matching names is rejected before credentials are read or Slack is called. Rename one conflicting profile; config is not changed automatically.
*   `--token-env` takes an environment-variable name, not the token value itself.

## Recover

| Symptom | Cause | Next |
|---|---|---|
| `bad_client_secret` from OAuth | App configured for confidential client | Import a slick-generated manifest, or enable PKCE in Slack |
| Slack rejects the OAuth redirect URL | Random callback port mismatch | Copy the exact local callback URL printed during login; pass it back as `--oauth-redirect-url` |
| `auth_failure: missing_scope` | The token lacks a required permission | Read `errors[0].details.action` and check the app's user scopes before requesting access. |

For `errors[0].details.needed_match`, `all` requires every listed scope,
`any` requires the one for the conversation type, and `reported` lists
Slack's suggestions. Keep the existing permissions the task needs. For
example, to add profile details to `users:read`, repeat the approved OAuth
login with `--scope users:read,users.profile:read`.

## Next

Confirm the intended profile is `valid` in `slick auth status --output=json`
before resuming the original command.
