---
slug: lookup-user
title: "Find user IDs, presence, status, and timezone"
description: "Find a Slack user by email, ID or name with Slick. Check their extended profile, presence, status or timezone."
when_to_use: "You need a stable user ID or profile details before contacting someone."
commands: ["slick lookup user"]
aliases: ["lookup_user"]
---

## Decide

Goal: Resolve a name, email, or partial filter to a stable Slack user ID (and optionally presence, status, timezone) before DM or human-aware work.

### question

*   I have an exact user ID: confirm with exact lookup if you need presence/status/tz.
*   I have a Slack email address: use `--email` with `users:read.email`.
*   I have part of a name: filter list.
*   I'm browsing: paginated list.

### extras (opt-in)

*   `--presence` — requires `--user` or `--email` and `users:read`.
*   `--profile` — fetch extended fields for one user with `users.profile:read`.
*   `--include-deleted` — list mode excludes deactivated users by default; opt in only for audits.

### Workflow checkpoints

*   Use lookup user to list users or inspect one user
*   Fetch presence, status, and timezone when needed
*   Prefer stable user IDs
*   Use --presence only when the token has presence visibility

## Run

*   List: `slick lookup user --max-items <n> --output=json`
*   Filter: `slick lookup user --filter <text> --max-items 20 --output=json`
*   Exact: `slick lookup user --user <user-id> --output=json`
*   Email: `slick lookup user --email alex@example.test --profile --output=json`
*   Cache (prime for shell completion + repeat discovery): `slick cache users --output=json`

### Behavior

*   Use the ID (`U123…`) in later commands. Display names can change.
*   Missing presence / custom-status fields are NOT errors; they reflect scope/policy.

## Save

> Requires `--output=json`.
*   `data.users[].id` [string, required] — feed to `message send --user` and elsewhere.
*   `data.users[].tz` [string, optional] — IANA tz for scheduling-aware logic.
*   `data.user.id` [string, required] — single lookup by ID, alias or email.
*   `data.user.profile` [object, optional] — display name, real name, title, pronouns, status emoji and expiration when available.
*   `data.user.presence` [string, optional] — only when `--presence` is set AND the token allows it.

## Preconditions

For one user, supply either `--user` or a single address with `--email`.
Omit list options such as `--filter`, `--max-items` and `--cursor`.

## Recover

*   For `users_not_found`, confirm the workspace and Slack profile email. Never guess the recipient from a partial match.
*   For `missing_scope`, check `errors[0].details.action`. If you only need the ID, omit `--profile` and `--presence` before requesting broader access.

## Next

*   Then: → `send_dm` (the DM-by-user wrapper).
*   Composes: → `cache_metadata` to keep this cheap across many calls.
