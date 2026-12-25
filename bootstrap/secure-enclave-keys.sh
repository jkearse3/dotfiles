#!/bin/bash

# Gives this Mac its Secure Enclave git key for GitHub SSH and commit signing,
# and on macOS 27 or later its hosts key for logins to every other host.
#
#   bootstrap/secure-enclave-keys.sh
#
# The Go program in secure-enclave-keys/ beside this script does the work and
# documents it. This wrapper builds it with the Go of the nixpkgs that this
# repository's flake.lock pins, so a fresh Mac needs only Nix. `--inputs-from`
# reads only that lock: Nix fetches nixpkgs but not dotfiles-private, which needs
# the key the program creates. The build reads only go.mod, go.sum, and the
# program from the checkout, so NIX_SKIP_JJ_SNAPSHOT=1 keeps this repository's
# `nix` wrapper from snapshotting the jj working copy first, which fails while jj
# cannot sign, and `warn-dirty false` drops Nix's note that the Git tree has
# uncommitted changes, which a jj working copy usually has.
#
# The Go variables override the user's Go settings file, flags, workspace,
# toolchain, experiments, and target system and architecture. They also keep the
# build's temporary files where this script removes them, and stop it from
# downloading anything: the program imports only the standard library. It is built
# and then run, not run with `go run`, which exits 1 for every failure and prints
# the status it hides.

repository=$(cd "$(dirname "$0")/.." && pwd) || exit 1
if ! command -v nix >/dev/null 2>&1; then
	echo 'secure-enclave-keys: Nix is not on PATH; install it as docs/installation.md, "Install Bootstrap Tools", describes, open a new terminal, then rerun' >&2
	exit 1
fi

if ! build=$(mktemp -d "${TMPDIR:-/tmp}/secure-enclave-keys-build.XXXXXX" 2>/dev/null); then
	echo "secure-enclave-keys: cannot create a temporary directory in ${TMPDIR:-/tmp}; set TMPDIR to a writable directory, then rerun" >&2
	exit 1
fi
trap 'rm -rf "$build"' EXIT

NIX_SKIP_JJ_SNAPSHOT=1 \
	GOENV=off GOFLAGS='' GOWORK=off GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0 \
	GOROOT='' GOOS='' GOARCH='' GOEXPERIMENT='' GOTMPDIR="$build" \
	nix run --option warn-dirty false --inputs-from "$repository" nixpkgs-unstable#go -- \
	-C "$repository" build -buildvcs=false -o "$build/secure-enclave-keys" ./bootstrap/secure-enclave-keys || exit

"$build/secure-enclave-keys" "$@"
