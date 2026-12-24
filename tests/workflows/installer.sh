#!/usr/bin/env bash
set -euo pipefail

installer="$PWD/docs/install.sh"
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
cd "$fixture"
mkdir bin releases
export PATH="$fixture/bin:$PATH" RELEASES="$fixture/releases"
export SLICK_INSTALL_DIR='./install dir' SLICK_NO_VERIFY=0

cat >bin/uname <<'SCRIPT'
#!/bin/sh
case "$1" in
-s) echo Linux ;;
-m) echo x86_64 ;;
*) exit 1 ;;
esac
SCRIPT
cat >bin/curl <<'SCRIPT'
#!/bin/sh
case "$1" in
-fsSLI) echo https://github.com/matcra587/slack-cli/releases/tag/v1.2.3 ;;
-fsSLO) cp "$RELEASES/${2##*/}" . ;;
*) exit 1 ;;
esac
SCRIPT
cat >bin/cosign <<'SCRIPT'
#!/bin/sh
set -eu
test "$1" = verify-blob
test "$4" = --certificate-identity
test "$5" = https://github.com/matcra587/slack-cli/.github/workflows/release.yml@refs/tags/v1.2.3
test "$6" = --certificate-oidc-issuer
test "$7" = https://token.actions.githubusercontent.com
test "$(cat "$3")" = valid
SCRIPT
chmod +x bin/*
archive=slick_1.2.3_linux_amd64.tar.gz
(
	cd releases
	printf '#!/bin/sh\necho fixture\n' > slick
	tar -czf "$archive" slick
	if command -v sha256sum >/dev/null; then
		sha256sum "$archive" >checksums.txt
	else
		shasum -a 256 "$archive" >checksums.txt
	fi
)

expect_failure() {
	local status=0
	sh "$installer" >out 2>err || status=$?
	if [[ "$status" != 1 || -e "$SLICK_INSTALL_DIR/slick" ]] || ! grep -Fq "$1" err; then
		printf 'FAIL installer expected %s (exit %s)\n' "$1" "$status" >&2
		exit 1
	fi
}

expect_failure 'could not download signature bundle'
echo invalid >releases/checksums.txt.sigstore.json
expect_failure 'cosign verification failed'
echo valid >releases/checksums.txt.sigstore.json
sh "$installer" >out 2>err
cmp releases/slick "$SLICK_INSTALL_DIR/slick"
echo 'PASS installer verification and relative destination'
