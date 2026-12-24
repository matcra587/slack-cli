---
description: "Install, build, and upgrade slick on macOS, Linux, and Windows."
---

# Installation

`slick` ships as a single static Go binary. Pick the tab for your platform in
[Quick start](#quick-start), or jump straight to a method:

*   [Homebrew](#homebrew) — recommended on macOS (Apple Silicon) and Linux.
*   [Pre-built binaries](#pre-built-binaries) — checksummed, signed tarballs.
*   [`go install`](#go-install) — any Go platform supported by slick's dependencies.
*   [From source](#from-source) — build with the pinned toolchain.

## Platform support

Pre-built archives and the Homebrew formula cover Linux (amd64/arm64) and
Apple Silicon macOS. Intel macOS installs through `go install` or a source
build. macOS requires version 13 (Ventura) or later, matching the
[Go 1.27 minimum](https://go.dev/doc/go1.27#darwin).

| Platform | Homebrew | Pre-built tarball | `go install` | From source |
|----------|:--------:|:-----------------:|:------------:|:-----------:|
| Linux · amd64 | ✓ | ✓ | ✓ | ✓ |
| Linux · arm64 | ✓ | ✓ | ✓ | ✓ |
| macOS · Apple Silicon (arm64) | ✓ | ✓ | ✓ | ✓ |
| macOS · Intel (amd64) | — | — | ✓ | ✓ |
| Windows · amd64/arm64 | — | — | See note | Build verified |

!!! note "Windows source builds"
    The current source cross-compiles for Windows on amd64 and arm64. The pinned
    `gechr/clog` dependency has a non-Unix terminal-resize fallback, so the former
    `syscall.SIGWINCH` compilation blocker no longer applies.

    Native Windows runtime behavior has not yet been verified. The release
    pipeline does not publish Windows archives, and the Homebrew
    instructions below target Linux and macOS.

    Source-build verification applies to this checkout. Tagged releases may use
    older dependencies: `go install …@latest` selects a published release, not
    unreleased changes. Build an updated source checkout for these fixes. WSL
    remains an alternative for using the published Linux binaries.

!!! note "No Intel-macOS binary"
    The release pipeline builds `linux/amd64`, `linux/arm64`, and
    `darwin/arm64` only. On Intel macOS, use [`go install`](#go-install)
    (which produces a working binary from source) or [build from
    source](#from-source). `brew install --HEAD` also compiles from source
    on any Homebrew platform.

## Quick start

=== "Linux"

    **Recommended** — Homebrew on amd64/arm64. You get `brew upgrade slick`
    for managed updates:

    ```sh
    brew install matcra587/tap/slick
    ```

    Without Homebrew, use a [signed release archive](#pre-built-binaries)
    or [install with Go](#go-install).

=== "macOS"

    **Recommended** — Homebrew on Apple Silicon. You get `brew upgrade slick`
    for managed updates:

    ```sh
    brew install matcra587/tap/slick
    ```

    Without Homebrew, use a [signed release archive](#pre-built-binaries)
    or [install with Go](#go-install).

    !!! note "Intel macs"
        No `darwin/amd64` bottle or tarball is published. Use [`go
        install`](#go-install), a [source build](#from-source), or `brew
        install --HEAD matcra587/tap/slick`.

=== "Windows"

    Build an updated source checkout with the toolchain selected by `go.mod`:

    ```powershell
    go build -o slick.exe ./cmd/slick
    .\slick.exe version
    ```

    Cross-compilation has been verified for Windows amd64 and arm64; native
    Windows runtime testing is still outstanding. No Windows release archive
    is published, and `go install …@latest` still selects the older tagged
    release. See [Platform support](#platform-support) for details.

    To use the published Linux binaries on Windows, install
    [WSL](https://learn.microsoft.com/windows/wsl/) and follow the Linux
    instructions.

## Homebrew

Recommended on macOS (Apple Silicon) and Linux (amd64/arm64).

```sh
brew install matcra587/tap/slick
```

The formula lives in [`matcra587/homebrew-tap`](https://github.com/matcra587/homebrew-tap)
and tracks the latest GitHub release. Upgrades come through `brew upgrade
slick`.

!!! tip "Source build via Homebrew"
    `brew install --HEAD matcra587/tap/slick` compiles the latest `main`
    with the Go toolchain and embeds version metadata. This is the one
    Homebrew path that works on Intel macOS.

## go install

```sh
go install github.com/matcra587/slack-cli/cmd/slick@latest
```

Installs the latest tagged release into `$(go env GOBIN)` (or
`$(go env GOPATH)/bin`).

!!! warning "No version metadata"
    This path does **not** embed version metadata — `slick version` will
    report `dev` / `unknown` because the version package reads compile-time
    `-X` ldflag overrides and `go install` doesn't supply them. If you need
    accurate `slick version` output, use Homebrew or the pre-built binaries
    instead, or build from a checkout via `mise run install` (which does set
    the ldflags).

## Pre-built binaries

Each [release](https://github.com/matcra587/slack-cli/releases) includes
archives for Linux amd64, Linux arm64, and macOS arm64. For CI, pin an
approved release and verify the signature on `checksums.txt` before checking
the archive and extracting `slick`.

Download the archive, `checksums.txt`, and `checksums.txt.sigstore.json` for
the same release into a new directory. Install [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/)
and run the following in that directory using Bash or Zsh. This example uses
Linux amd64. Set `platform` to `linux_arm64` or `darwin_arm64` as needed.

```sh
(
    set -eu
    version=v0.6.0
    platform=linux_amd64
    archive="slick_${version#v}_${platform}.tar.gz"

    repo=https://github.com/matcra587/slack-cli
    workflow="$repo/.github/workflows/release.yml"
    cosign verify-blob \
        --bundle checksums.txt.sigstore.json \
        --certificate-identity "$workflow@refs/tags/$version" \
        --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
        checksums.txt
    awk -v file="$archive" '$2 == file { print $1 "  " file }' checksums.txt \
        > selected-checksum.txt
    if command -v sha256sum >/dev/null; then
        sha256sum -c selected-checksum.txt
    else
        shasum -a 256 -c selected-checksum.txt
    fi
    tar xzf "$archive" slick
    mkdir -p "$HOME/.local/bin"
    install -m 0755 slick "$HOME/.local/bin/slick"
)
```

Add `$HOME/.local/bin` to your `PATH` and run `slick version` to confirm the release.

## From source

```sh
git clone https://github.com/matcra587/slack-cli
cd slack-cli
mise install --locked         # provision pinned toolchain
mise run install              # go install ./cmd/slick with version metadata
slick version
```

`mise run build` writes a release-style binary to
`./dist/slick-<goos>-<goarch>` if you need to test the artifact shape used
in release.

## Verifying the install

```sh
slick version
```

Should print the installed version, commit, branch, build time, and
`built by` (one of `goreleaser`, `homebrew`, or the local user for a dev
build).

## Upgrading

| Install path | Upgrade |
|---|---|
| Homebrew | `brew upgrade slick` |
| go install | `go install github.com/matcra587/slack-cli/cmd/slick@latest` |
| Pre-built | Re-download from [releases](https://github.com/matcra587/slack-cli/releases) |
| From source | `git pull && mise run install` |

!!! info "No self-updater"
    slick does not currently ship a `slick update` self-updater; upgrade
    through whichever install path you chose.

## See also

*   [README](https://github.com/matcra587/slack-cli#readme) — quick start.
*   [`version`](version.md) — what the installed binary reports.
*   [`auth`](auth.md#auth-login) — once installed, authenticate a workspace.
