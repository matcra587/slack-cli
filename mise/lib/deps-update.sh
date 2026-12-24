#!/usr/bin/env bash
# Resolve direct dependency updates before changing the module files.
set -euo pipefail

query="${DEPS_UPDATE_QUERY:-patch}"

case "$query" in
patch | latest) ;;
*)
	echo "unsupported dependency update query: $query" >&2
	exit 2
	;;
esac

# An unavailable tool of a dependency must not block direct module updates.
modules="$(
	go list -m -e -f \
		'{{if not .Indirect}}{{if .Error}}! {{.Path}}{{else if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' \
		all
)"

updates=()
while read -r module current; do
	if [[ "$module" == "!" ]]; then
		echo "cannot load module: $current" >&2
		exit 1
	fi
	if [[ -z "$module" || -z "$current" ]]; then
		continue
	fi
	update=""
	case "$query" in
	patch)
		update="$(go list -m -f '{{.Version}}' "$module@patch")"
		;;
	latest)
		update="$(
			go list -m -u -f \
				'{{ if .Update }}{{ .Update.Version }}{{ end }}' \
				"$module"
		)"
		;;
	esac

	if [[ -n "$update" && "$update" != "$current" ]]; then
		updates+=("-require=${module}@${update}")
	fi
done <<< "$modules"

if ((${#updates[@]} == 0)); then
	exec go mod tidy
fi

# Treat updates as minimums. A patch can require a newer version of
# another direct dependency than its own patch query selected.
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
cp go.mod "$stage/go.mod"
if [[ -f go.sum ]]; then
	cp go.sum "$stage/go.sum"
fi
go mod edit -modfile="$stage/go.mod" "${updates[@]}"
go mod tidy -modfile="$stage/go.mod"
go mod verify -modfile="$stage/go.mod"
cp "$stage/go.mod" go.mod
if [[ -f "$stage/go.sum" ]]; then
	cp "$stage/go.sum" go.sum
fi
