#!/usr/bin/env bash

set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "usage: migrate-test <migrate-git-key-handle-name>" >&2
	exit 2
fi

migrate=$1
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT

old="$root/ssh/git_secure_enclave"
new="$root/ssh/id_ecdsa_sk_rk_git"

# Fails unless file `$1` equals stdin byte for byte.
expect_output() {
	cat >"$root/expected-output"
	if ! cmp "$root/expected-output" "$1"; then
		diff -u "$root/expected-output" "$1" >&2 || true
		exit 1
	fi
}

# Recreates the ssh directory holding exactly the named files, each containing
# its own name so a test can tell which file ended up where.
make_ssh_dir() {
	rm -rf -- "$root/ssh"
	mkdir "$root/ssh"
	local name
	for name in "$@"; do
		echo "$name" >"$root/ssh/$name"
	done
}

# Lists the ssh directory's files with their contents.
list_ssh_dir() {
	(cd "$root/ssh" && for name in *; do
		[[ -e $name ]] && echo "$name: $(cat -- "$name")"
	done) >"$root/listing"
	expect_output "$root/listing"
}

# Fails unless `check` exits with status `$1`.
expect_check() {
	local status=0
	"$migrate" check "$old" "$new" >"$root/stdout" 2>"$root/stderr" || status=$?
	if [[ $status -ne $1 ]]; then
		echo "check exited $status, expected $1" >&2
		exit 1
	fi
	expect_output "$root/stdout" </dev/null
	expect_output "$root/stderr" </dev/null
}

# Fails unless `migrate` succeeds and prints nothing.
expect_no_move() {
	"$migrate" migrate "$old" "$new" >"$root/stdout" 2>"$root/stderr"
	expect_output "$root/stdout" </dev/null
	expect_output "$root/stderr" </dev/null
}

# A handle under the new name passes the check and is left alone, even beside
# a leftover old pair.
make_ssh_dir id_ecdsa_sk_rk_git id_ecdsa_sk_rk_git.pub
expect_check 0
expect_no_move
make_ssh_dir id_ecdsa_sk_rk_git id_ecdsa_sk_rk_git.pub \
	git_secure_enclave git_secure_enclave.pub
expect_check 0
expect_no_move
list_ssh_dir <<'EOF2'
git_secure_enclave: git_secure_enclave
git_secure_enclave.pub: git_secure_enclave.pub
id_ecdsa_sk_rk_git: id_ecdsa_sk_rk_git
id_ecdsa_sk_rk_git.pub: id_ecdsa_sk_rk_git.pub
EOF2

# A complete old pair passes the check and moves onto the new names.
make_ssh_dir git_secure_enclave git_secure_enclave.pub
expect_check 0
"$migrate" migrate "$old" "$new" >"$root/stdout" 2>"$root/stderr"
expect_output "$root/stdout" <<EOF2
moved $old to $new
moved $old.pub to $new.pub
EOF2
expect_output "$root/stderr" </dev/null
list_ssh_dir <<'EOF2'
id_ecdsa_sk_rk_git: git_secure_enclave
id_ecdsa_sk_rk_git.pub: git_secure_enclave.pub
EOF2

# A second run changes nothing, so it prints nothing.
expect_check 0
expect_no_move

# An incomplete old pair, or one whose new names are partly taken, fails the
# check and stays where it is.
for files in \
	"git_secure_enclave" \
	"git_secure_enclave.pub" \
	"id_ecdsa_sk_rk_git git_secure_enclave git_secure_enclave.pub" \
	"id_ecdsa_sk_rk_git.pub git_secure_enclave git_secure_enclave.pub"; do
	# shellcheck disable=SC2086 # `files` is a space-separated list of names.
	make_ssh_dir $files
	(cd "$root/ssh" && ls) >"$root/before"
	expect_check 1
	expect_no_move
	(cd "$root/ssh" && ls) >"$root/after"
	expect_output "$root/after" <"$root/before"
done

# A dangling symlink takes a new name too.
make_ssh_dir git_secure_enclave git_secure_enclave.pub
ln -s "$root/missing" "$new"
expect_check 1
expect_no_move

# With no handle under either name, the check fails.
make_ssh_dir
expect_check 1
expect_no_move

echo "ok - migrate-git-key-handle-name"
