#!/usr/bin/env bash

set -euo pipefail

usage() {
	cat <<'USAGE'
usage: packages/go-modules/update.sh [--latest] [--dry-run]

Tidy the root go.mod and go.sum, and pin the modules they require in
modules.json. Run it after changing what the Go CLIs import.

Options:
  --latest    Update every module to its latest release first.
  --dry-run   Print the new requirements and hash without editing files.
  -h, --help  Show this help text.

It works on a copy, so a failed run changes nothing. Go and nixpkgs are the ones
flake.lock pins.
USAGE
}

latest=0
dry_run=0
while [[ $# -gt 0 ]]; do
	case "$1" in
	--latest) latest=1 ;;
	--dry-run) dry_run=1 ;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "error: unknown argument: $1" >&2
		usage >&2
		exit 2
		;;
	esac
	shift
done

repository="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
package=packages/go-modules
work="$(cd "$(mktemp -d)" && pwd -P)"
trap 'rm -rf "$work"' EXIT

# `go mod tidy` reads every Go file of the module, which leaves out hidden
# folders.
while IFS= read -r -d '' file; do
	mkdir -p "$work/$(dirname "$file")"
	cp "$repository/$file" "$work/$file"
done < <(cd "$repository" && find . \( -name '.?*' -o -name node_modules \) -prune -o -name '*.go' -print0)
cp "$repository/go.mod" "$repository/go.sum" "$work/"
mkdir -p "$work/$package"
cp "$repository/$package/package.nix" "$work/$package/"

pinned_go() {
	GOTOOLCHAIN=local GOWORK=off nix shell --inputs-from "$repository" nixpkgs-unstable#go \
		--command go -C "$work" "$@"
}
if [[ $latest -eq 1 ]]; then
	pinned_go get -u ./...
fi
pinned_go mod tidy

# Writes modules.json for the requirements in `$work` with `vendor_hash`.
write_pin() {
	local vendor_hash=$1
	cat "$work/go.mod" "$work/go.sum" >"$work/requirements"
	jq -n --arg requirements "$(nix hash file --type sha256 --base16 "$work/requirements")" \
		--arg vendor "$vendor_hash" \
		'{ requirementsSha256: $requirements, vendorHash: $vendor }' >"$work/$package/modules.json"
}

# Nix reports the right hash when a download does not match the pinned one.
write_pin "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
nixpkgs="$(nix eval --raw --inputs-from "$repository" nixpkgs-unstable#path)"
if build_output="$(nix build --no-link --impure --expr \
	"(import $nixpkgs { config = { }; overlays = [ ]; }).callPackage $work/$package/package.nix { }" 2>&1)"; then
	echo "error: the download matched a placeholder hash" >&2
	exit 1
fi
vendor_hash="$(sed -nE 's/^[[:space:]]*got:[[:space:]]*(sha256-[^[:space:]]+)$/\1/p' <<<"$build_output" | tail -n 1)"
if [[ -z $vendor_hash ]]; then
	echo "error: Nix did not report the hash of the Go modules:" >&2
	printf '%s\n' "$build_output" >&2
	exit 1
fi
write_pin "$vendor_hash"

grep -E '^(require )?[[:space:]]*[^[:space:]]+ v[0-9]' "$work/go.mod" | sed -E 's/^(require )?[[:space:]]*//' || true
echo "vendorHash = $vendor_hash"
if [[ $dry_run -eq 0 ]]; then
	cp "$work/go.mod" "$work/go.sum" "$repository/"
	cp "$work/$package/modules.json" "$repository/$package/"
fi
