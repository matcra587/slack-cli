# slack-cli

## Product

`slick` is a headless Slack CLI for agents, scripts, CI jobs, and human users.
The name is a short play on `slack-cli`: the repository and module stay
`slack-cli`, while the installed binary is `slick`. Runtime Slack commands are
non-interactive. Machine success and failure envelopes go to stdout; human diagnostics
and errors go to stderr. Result-write failures use exit 8 and must not trigger
blind mutation retries.

## Local Workflow

- Tasks are defined in `mise/conf.d/tasks.development.toml` and `mise/tasks/`.
- List tasks with `mise tasks`.
- Run the main check with `mise run check`.
- Run `mise run shell:check` for shell tasks, shared helpers, and workflow tests.
- Run `mise run mise:check` for mise formatting and task definitions.
- Run uncached Go tests with `mise run test:all` and the separately tagged
  integration suite with `mise run test:integration`.
- On Linux, run `mise run test:terminal` for Steep tests or
  `mise run test:record` to also save synthetic GIFs under ignored `bin/steep/`.
- Validate release config with `mise run release:check`.
- Validate workflows with `actionlint -color .github/workflows/*.yml`.
- Validate workflow security with
  `zizmor --persona pedantic --offline --no-progress --color never .github/`.
- Project tools are pinned through `mise/conf.d/tools*.toml` and `mise/mise.lock`.
- Use mise 2026.11.9 or later. `.miserc.toml` selects development by default.
- Use `mise -E production exec -- go build ./cmd/slick` for a build with the
  shared compiler. Production does not load project developer tools or tasks.
- Install project tools with `mise install --locked`.
- Tool requests use `latest`; `mise/mise.lock` records the resolved versions.
  Use `mise lock --bump` to update them, then review the lockfile and run checks.
- Markdown lint configuration is in `.rumdl.toml`; fixture Markdown under
  `testdata/**` is excluded there.

## Repository Map

- `cmd/slick/`: Cobra commands and CLI behavior.
- `auth/`: Public saved-workspace authentication for Go programs.
- `api/`: Public authenticated client, native SDK access, and reusable helpers.
- `internal/agent/`: agent detection and attribution helpers.
- `internal/agentguides/`: embedded runbooks for `slick agent guide`.
- `internal/agenthelp/`: command discovery and host contract metadata.
- `internal/credentials/`: credential resolution and OAuth refresh.
- `internal/slackcatalog/`: published method contracts and pinned SDK inventory.
- `internal/config/`: TOML profiles, migrations, credential references, and
  workspace resolution.
- `internal/ratelimit/`: Slack Web API method tiers, throttling, and 429 retry.
- `internal/blockkit/`: Block Kit types, Markdown conversion, rendering, and
  validation.
- `tests/integration/`: built-binary pipe, loopback HTTP and terminal tests.
- `tests/live/`: isolated Slack tests with independent verification and cleanup.
- `testdata/`: fixtures.

## Implementation Notes

- Task commands use `slack-go/slack`. Public `api` and `auth` packages let Go
  applications reuse saved authentication and the native SDK.
- Block Kit JSON is the canonical rich-content contract. Markdown input is
  converted through `internal/blockkit`; unsupported block-level Markdown preserves
  readable source text as fallback.
- `--blocks` is command-local input for raw Slack Block Kit JSON arrays.
  Use `--output=json` for structured results.
- Token values must not appear in argv, TOML, stdout, stderr, docs, or examples.
- Config stores keychain or secret-manager references.
- Workspace selection resolves exactly one active profile through `--workspace`
  or `default_workspace`.
- Config paths come from XDG config home unless `SLICK_CONFIG` is set;
  default is `~/.config/slick/config.toml`. `SLACK_CLI_CONFIG` remains as a
  legacy override.
- Metadata cache paths come from XDG cache home; default is
  `~/.cache/slick/<profile>/` for short portable names. Other names use stable,
  bounded folder identifiers. Do not reuse legacy underscore-mapped folders for
  affected profiles when reading, writing, or clearing caches.
- Path inputs use `gechr/x` expansion for `~` and environment variables.
- Mutations support `--dry-run`; `message delete` also requires `--force`.
- `message send --user` accepts repeated, comma-separated, and email-address
  recipients; email lookup uses `users.lookupByEmail`.
- `status set|clear` mutates the authenticated user's Slack profile and
  requires a user token with `users.profile:write`.
- Slack permission failures such as `missing_scope`, `not_in_channel`, and
  `no_permission` map to structured CLI errors.

## Testing

Test offline by default. Choose the smallest test that observes the behavior.
Use Go unit tests for local logic and `tests/integration/` for built-binary
contracts. Check stdout and stderr separately, decode machine envelopes and
assert exit codes.

Use `internal/testutil.NewSlackServer` when a command test needs Slack requests.
Check loopback request values, counts and retries, then verify the resulting
state. Compare the meaning of human, JSON and compact output. For dry runs,
confirm no mutation occurred and no receipt claims the action completed.

For a regression, reproduce the named failure before the fix and rerun it
afterwards. Cover relevant negative cases, including empty output or duplicate
writes. Use deterministic synthetic fixtures that distinguish absent fields,
null and empty values. Use focused helpers and table cases for shared checks.

Use Steep when behavior depends on a terminal. Wait for visible state or a
request before sending keys. Avoid sleeps. Check the exit, displayed result
and independent effect. Prefer semantic assertions. Review snapshot diffs
when testing layout. Record only synthetic sessions and omit raw responses
and real identifiers.

Follow [the live test runbook](tests/live/README.md) for explicitly approved,
isolated Slack tests. Check release workflow changes with
`mise run release:check`, `actionlint` and `zizmor`.

## Live Slack Runbooks

- Live tests should cover parent messages, replies, edits, reactions, deletes,
  search, pagination, and cleanup.
- Live message content should look like real user content, such as a PR review,
  incident update, or release note.
- Use a distinctive run ID in live-test messages.
- Cleanup targets require exact Slack `channel.id` and `ts` values.
- Search cleanup must paginate until no matches remain.
- Separate CLI processes do not share proactive throttle state.
- Structured rate-limit errors include `retry_after_seconds`.
- Slack history text can flatten visual formatting. Inspect `blocks` or the
  Slack UI when validating rendered formatting.
