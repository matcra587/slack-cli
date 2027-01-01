# Contributing

## Setup

```bash
mise install
mise run deps
mise run build
```

`mise run build` writes `./dist/slick-<goos>-<goarch>`.
The repository is `slack-cli`; the installed command is `slick`, a short play
on `slack-cli`.

## Checks

```bash
mise run check
mise run test:all
mise run test:integration
mise run release:check
actionlint -color .github/workflows/*.yml
zizmor --persona pedantic --offline --no-progress --color never .github/
```

## Testing

Test offline by default. `mise run test:all` runs uncached Go tests. Run
`mise run test:integration` separately for tests behind the `integration`
build tag.

For a regression, run the smallest relevant test before the fix. Confirm
the named case fails for the expected reason, then rerun it after the fix.
Choose the test by what a caller can observe.

*   **Local logic** belongs in a Go unit test. Use table cases when inputs
    share assertions. Keep absent fields, null and empty values distinct.
*   **Slack requests** in command tests can use `testutil.NewSlackServer`
    with synthetic responses. Check request values and counts, including
    retries. Verify the resulting state and confirm dry runs make no writes. The
    [reaction tests](cmd/slick/reaction_contract_test.go) check the target,
    an empty result and rejection before any request.
*   **Pipe contracts** need the built binary. Check exit status, decoded
    stdout and stderr independently. Check that human, JSON and compact
    output convey the same result. A dry-run receipt should describe the
    planned action without implying completion. The
    [parse tests](tests/integration/parse_metadata_test.go) cover failures
    across output formats.
*   **Terminal behavior** needs a PTY. The
    [Steep tests](tests/integration/terminal_linux_test.go) wait for prompts
    or a poll before sending keys and check the exit and result. Verify
    saved files or server state separately. Prefer semantic assertions and
    review snapshot diffs when testing layout.

To rerun one terminal case on Linux, use the named test.

```bash
go test -tags=integration -count=1 -run '^TestTerminalWatchCancel$' -v ./tests/integration
```

Run `mise run test:terminal` for the Linux terminal suite. To record the
synthetic sessions, use `mise run test:record` and review the GIFs in the
ignored `bin/steep/` directory. Keep real identifiers and raw responses out
of recordings and fixtures.

For explicitly approved live checks, follow the
[isolated Slack runbook](tests/live/README.md) for target verification and
cleanup.

## Documentation

Mise installs Zensical with uv and a private Python runtime. When updating
the docs tools, commit `mise/mise.lock` together with the generated files in
`mise/.mise/locks/pypi-zensical/`. Both docs tasks use that environment.

```sh
mise run docs:build
mise run docs:serve
```

The build uses strict link validation. The preview runs at
`http://localhost:4000/`. Stop the preview before running a clean build; both
commands write to `site/`.

## Hooks

```bash
mise exec -- hk install --mise
mise run pre-commit
mise exec -- hk check --all --check
mise exec -- hk fix --all
```

## Common Tasks

```bash
mise tasks
mise run fmt
mise run lint
mise run lint:fix
mise run vet
mise run security
mise run deps:update
```

### Checking output and import rules

`mise run lint` runs GoSec, Depguard and Ruleguard together. Keep command
parsing and logging out of `api/` and `auth/`. Use the command context for
results and diagnostics so each stream keeps its terminal settings and reports
write failures. Only `cmd/slick/main.go` sets the process exit code for Slick.

After changing `.golangci.yml` or `ruleguard/output.go`, run
`mise exec -- hk test --step golangci-lint`. The fixtures check that valid
code passes and each rejected example produces the expected diagnostic.

### Reviewing GoSec findings

`mise run security` runs GoSec and govulncheck. Run `mise run security:gosec`
for GoSec alone. After verifying a finding, record any accepted exception on
the reported line with the specific rule IDs and a reason. For example,
`// #nosec G204 -- The executable comes from a fixed list of browser openers.`
Both the rule ID and the reason are required.

Run `mise run security:audit` to ignore those exceptions and review all
findings again. It exits nonzero when it finds issues, including accepted ones.

## Repository Layout

| Path | Purpose |
| --- | --- |
| `cmd/slick/` | Cobra root, persistent flags, runtime wiring |
| `internal/agent/` | Agent/CI environment detection and attribution labels |
| `auth/` | Public saved-workspace authentication for Go callers |
| `api/` | Public Slack client and reusable API helpers |
| `internal/agentguides/` | Embedded runbooks served by `slick agent guide` |
| `internal/agenthelp/` | Command discovery and host contract metadata |
| `internal/credentials/` | Credential resolution and OAuth refresh |
| `internal/slackcatalog/` | Official method metadata and SDK coverage inventory |
| `internal/blockkit/` | Block Kit types, Markdown conversion, validation |
| `internal/cli/` | Per-command packages (`auth`, `message`, `reply`, `history`, `lookup`, `react`, `status`, `file`, `cache`, `config`, `workspace`, `manifest`, `agent`) plus shared `output`, `runtime`, `completion`, `slackclient` |
| `internal/config/` | TOML profile loading, migrations, credential references, workspace resolution |
| `internal/ratelimit/` | Slack Web API method tiers, throttling, 429 retry |
| `internal/version/` | Build-time `-X` ldflag receivers for `slick version` |
| `docs/` | Published docs site (Zensical, sources under `docs/`, built to `site/`) |
| `tests/integration/` | Built-binary pipe, loopback HTTP and terminal tests |
| `tests/live/` | Optional tests against a real Slack workspace (`mise run test:live`) |
| `testdata/` | Fixtures consumed by unit and integration tests |
| `mise/tasks/` and `mise/conf.d/tasks.development.toml` | Local task definitions |

## Conventions

*   The binary is `slick`. The repository and Go module are `slack-cli`.
*   Runtime Slack commands are non-interactive. Stdout is structured command
  data; stderr is diagnostics. `slick auth login` and `slick config init`
  are the only interactive commands.
*   Output mode is one knob: `--output=auto|human|json|compact`. Agent-mode
  rendering is triggered by env detection or `FORCE_AGENT_MODE=1`.
*   Token values must not appear in argv, TOML, stdout, stderr, docs, or
  examples. Config stores keychain or secret-manager references.
*   Output styling rules and field-order policy live at the top of
  [`internal/cli/output/output.go`](internal/cli/output/output.go). An
  AST-walking test enforces field order on every CI run
  ([`internal/cli/output/field_order_test.go`](internal/cli/output/field_order_test.go)).
*   [`CLAUDE.md`](CLAUDE.md) documents the broader project guidelines used
  when working with AI assistants on this repo.

## Commits

Use Conventional Commits:

```text
<type>[(scope)][!]: <subject>
```

Common types: `feat`, `fix`, `docs`, `test`, `refactor`, `build`, `ci`,
`chore`. The pre-commit hook enforces this format and runs the standard
local checks; do not bypass it without a reason.

### Release notes

Goreleaser builds the GitHub release changelog from commits between tags,
filtered through the `changelog.filters.exclude` patterns in
[`.goreleaser.yml`](.goreleaser.yml). Commits whose subject matches any of
the following prefixes, with or without a scope such as `(cli)`, are
**excluded** from the rendered changelog:

| Excluded prefix | Why |
|---|---|
| `docs:` | Documentation-only changes |
| `style:` | Formatting / whitespace / cosmetic |
| `chore:` | Maintenance, deps bumps, housekeeping |
| `ci:` | CI workflow changes |
| `test:` | Tests only |
| `build(docs):` | Documentation build tooling |

Breaking subjects marked with `!` remain visible, including `chore(deps)!:`.
`feat:`, `fix:`, `refactor:`, other `build:`, and `perf:` commits **do** appear
in the changelog. Pick the prefix that reflects what the reader of release
notes should care about — a `chore: bump foo` that secretly contains a
breaking change should be reclassified as `fix` or `feat!`.

## Releasing

```bash
mise run release -- v0.8.1
```

The release task verifies the working tree is clean and up to date with
`origin/main`, runs `mise run ci` plus `mise run release:check`, then
creates an annotated tag and pushes it. The
[`release`](.github/workflows/release.yml) workflow builds binaries with
GoReleaser, signs `checksums.txt` with cosign, publishes the GitHub
release, and triggers the [Homebrew
tap](https://github.com/matcra587/homebrew-tap) to update the formula.

## Pull Requests

Open pull requests against `main`. Describe what changed and why.
