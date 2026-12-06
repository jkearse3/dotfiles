#!/usr/bin/env bash

# Tests bootstrap/secure_enclave_keys.py against stand-ins for sc_auth and
# ssh-keygen (stubs/), whose output reproduces what the real tools printed for
# throwaway keys (fixtures/). Usage: secure-enclave-keys-test.sh <python3>
# <secure_enclave_keys.py> <stubs> <fixtures> <git handle path> <hosts handle
# path>, each handle path relative to the home directory. The script runs as
# bootstrap/secure-enclave-keys.sh runs it, under `python3 -I`, with an empty
# environment apart from HOME and TMPDIR in a temporary directory and the
# variables below.

set -euo pipefail

python=$1
script=$2
stubs=$3
fixtures=$4
handle_relative=$5
hosts_relative=$6

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
state=$work/state
mkdir -p "$state" "$work/tmp"
export SECURE_ENCLAVE_KEYS_TEST_STATE=$state
export SECURE_ENCLAVE_KEYS_TEST_FIXTURES=$fixtures

fail() {
	echo "not ok - $*" >&2
	echo "--- stdout" >&2
	cat "$work/stdout" >&2 || true
	echo "--- stderr" >&2
	cat "$work/stderr" >&2 || true
	exit 1
}

ok() {
	echo "ok - $*"
}

# A fresh home for each scenario, without ~/.ssh.
fresh_home() {
	rm -rf "${work:?}/home"
	mkdir "$work/home"
	: >"$state/identities"
	rm -f "$state/locked" "$state/stuck" "$state/wrong-key" "$state/single-export" "$state/macos" "$state/list-fails" "$state/create-fails"
}

# Runs the script with arguments $2... and checks that it exits with $1.
expect() {
	local expected=$1 status=0
	shift
	: >"$state/log"
	env -i HOME="$work/home" TMPDIR="${tmpdir:-$work/tmp}" USER=test \
		SECURE_ENCLAVE_KEYS_TEST_STUBS="$stubs" SECURE_ENCLAVE_KEYS_TEST_STATE="$state" \
		SECURE_ENCLAVE_KEYS_TEST_FIXTURES="$fixtures" \
		SECURE_ENCLAVE_KEYS_TEST_EXPORT_SECONDS="${export_seconds:-30}" \
		SSH_AUTH_SOCK=/should/not/be/used \
		SSH_ASKPASS=/should/not/be/used \
		"$python" -I "$script" "$@" >"$work/stdout" 2>"$work/stderr" </dev/null || status=$?
	[ "$status" = "$expected" ] || fail "secure_enclave_keys.py $* exited $status, expected $expected"
	[ -z "$(ls -A "$work/tmp")" ] || fail "secure_enclave_keys.py $* left temporary files: $(ls -A "$work/tmp")"
}

contains() {
	grep -qF -- "$2" "$work/$1" 2>/dev/null || grep -qF -- "$2" "$state/$1" 2>/dev/null || fail "$1 lacks: $2"
}

# Checks that a failure wrote exactly one line, its secure-enclave-keys: cause,
# to stderr.
one_line_stderr() {
	if [ "$(wc -l <"$work/stderr")" -ne 1 ] || ! grep -q '^secure-enclave-keys: ' "$work/stderr"; then
		fail "stderr is not one secure-enclave-keys: line"
	fi
}

lacks() {
	if grep -qF -- "$2" "$work/$1" 2>/dev/null || grep -qF -- "$2" "$state/$1" 2>/dev/null; then
		fail "$1 unexpectedly contains: $2"
	fi
}

handle=$work/home/$handle_relative
hosts=$work/home/$hosts_relative
key1=$(cut -d' ' -f1,2 "$fixtures/key1.pub")
key2=$(cut -d' ' -f1,2 "$fixtures/key2.pub")
git_hash=F7D94CA2A0F18E471C38856CD5BAF175A5EBAB96
hosts_hash=0000000000000000000000000000000000000002

# Gives the Mac both identities as the script creates them: git takes the
# first fixture key and hosts the second.
both_identities() {
	echo "git|$git_hash|$fixtures/key1.pub|git" >"$state/identities"
	echo "hosts|$hosts_hash|$fixtures/key2.pub|hosts" >>"$state/identities"
}

# The stand-in sc_auth prints exactly what the real one printed for the
# fixture identity, which was captured under an earlier label, git-personal;
# the label only fills its column.
fresh_home
echo "git-personal|$git_hash|$fixtures/key1.pub|Git - Fixture Mac - Secure Enclave" >"$state/identities"
PATH=$stubs:$PATH sc_auth list-ctk-identities | cmp -s - "$fixtures/sc_auth-list.txt" || fail "stand-in sc_auth table differs from fixtures/sc_auth-list.txt"
PATH=$stubs:$PATH sc_auth list-ctk-identities -t ssh | cmp -s - "$fixtures/sc_auth-list-ssh.txt" || fail "stand-in sc_auth -t ssh table differs from fixtures/sc_auth-list-ssh.txt"
: >"$state/identities"
PATH=$stubs:$PATH sc_auth list-ctk-identities | cmp -s - "$fixtures/sc_auth-list-empty.txt" || fail "stand-in sc_auth empty table differs"
ok "the stand-in sc_auth reproduces the real tables"

fresh_home
expect 1 --frobnicate
contains stderr "secure-enclave-keys: unknown argument --frobnicate; see bootstrap/secure-enclave-keys.sh --help"
one_line_stderr
lacks log "create-ctk-identity"
ok "an unknown argument is refused in one line before anything is created"

fresh_home
expect 1 --name "Personal Laptop"
contains stderr "secure-enclave-keys: unknown argument --name; see bootstrap/secure-enclave-keys.sh --help"
one_line_stderr
lacks log "create-ctk-identity"
ok "the earlier --name is refused like any other argument"

fresh_home
touch "$state/locked"
expect 1
contains stderr "cannot export the git key's handle; unlock the screen and rerun"
contains stderr "delete the identity (sc_auth delete-ctk-identity -h $git_hash) and rerun"
one_line_stderr
contains log "sc_auth create-ctk-identity -l git -k p-256-ne -t none"
contains log "sc_auth create-ctk-identity -l hosts -k p-256-ne -t none"
[ ! -e "$work/home/.ssh" ] || fail "a failed export created ~/.ssh"
rm "$state/locked"
ok "a fresh Mac gets both identities, and a failed export installs nothing and says how to recover"

expect 0
contains log "ssh-keygen -w /usr/lib/ssh-keychain.dylib -K -N "
lacks log "create-ctk-identity"
[ "$(/usr/bin/stat -f %Lp "$work/home/.ssh")" = 700 ] || fail ".ssh directory mode"
for file in "$handle" "$hosts"; do
	[ "$(/usr/bin/stat -f %Lp "$file")" = 600 ] || fail "$file mode"
	[ "$(/usr/bin/stat -f %Lp "$file.pub")" = 644 ] || fail "$file.pub mode"
done
[ "$(cat "$handle")" = "stand-in handle for $fixtures/key1.pub" ] || fail "installed the wrong git handle"
[ "$(cat "$hosts")" = "stand-in handle for $fixtures/key2.pub" ] || fail "installed the wrong hosts handle"
contains stdout "  $key1"
contains stdout "  $key2"
contains stdout "https://github.com/settings/ssh/new"
contains stdout "Authentication Key and once as a Signing Key, each with a title you choose"
contains stdout "Add it to ~/.ssh/authorized_keys on each machine this Mac should log in to,"
contains stdout "hosts@personal-laptop."
contains stdout "export GIT_SSH_COMMAND=\"ssh -i $handle -o IdentitiesOnly=yes -o IdentityAgent=none -o SecurityKeyProvider=/usr/lib/ssh-keychain.dylib\""
[ ! -s "$work/stderr" ] || fail "success wrote to stderr"
ok "a rerun reuses both identities, creates ~/.ssh, installs both handles, and prints each key and where it goes"

touch "$state/locked"
expect 0
lacks log "-K"
contains stdout "  $key1"
contains stdout "  $key2"
rm "$state/locked"
ok "a rerun with both handles matching prints without exporting, so a locked screen does not matter"

cp "$fixtures/key3.pub" "$handle.pub"
echo "old handle" >"$handle"
echo "kept hosts handle" >"$hosts"
expect 0
contains log "-K"
[ "$(cat "$handle")" = "stand-in handle for $fixtures/key1.pub" ] || fail "did not replace a stale git handle"
[ "$(cat "$hosts")" = "kept hosts handle" ] || fail "replaced a hosts handle that matched"
ok "a stale git handle is replaced by a fresh export and a matching hosts handle is kept"

rm "$hosts" "$hosts.pub"
expect 0
[ "$(cat "$hosts")" = "stand-in handle for $fixtures/key2.pub" ] || fail "did not install a missing hosts handle"
ok "a missing hosts handle is exported and installed"

rm "$hosts" "$hosts.pub"
touch "$state/locked"
expect 1
contains stderr "cannot export the hosts key's handle; unlock the screen and rerun"
contains stderr "(sc_auth delete-ctk-identity -h $hosts_hash)"
one_line_stderr
[ ! -e "$hosts" ] || fail "a failed export installed a hosts handle"
rm "$state/locked"
ok "a missing hosts handle with the screen locked says to unlock and rerun"

expect 0
cp "$fixtures/key3.pub" "$handle.pub"
echo "old handle" >"$handle"
touch "$state/wrong-key"
expect 1
contains stderr "the exported key does not match the git identity"
contains stderr "Delete the identity (sc_auth delete-ctk-identity -h $git_hash) and rerun"
one_line_stderr
[ "$(cat "$handle")" = "old handle" ] || fail "a mismatched export replaced the handle"
rm "$state/wrong-key"
ok "an export of another key leaves the existing files"

touch "$state/stuck"
export_seconds=2
expect 1
unset export_seconds
contains stderr "unlock the screen and rerun"
one_line_stderr
[ "$(cat "$handle")" = "old handle" ] || fail "a stuck export replaced the handle"
if /usr/bin/pgrep -f "sleep 600" >/dev/null 2>&1; then
	/usr/bin/pkill -f "sleep 600" || true
	fail "a stuck export was left running"
fi
rm "$state/stuck"
ok "a stuck export is stopped"

fresh_home
both_identities
touch "$state/single-export"
expect 1
contains stderr "ssh-keygen -K exported only one Secure Enclave key, unnamed, as releases before macOS 27 do, though sw_vers reports a later one"
one_line_stderr
[ ! -e "$work/home/.ssh" ] || fail "an unnamed export installed something"
ok "a macOS 27 whose ssh-keygen exports only one key, unnamed, is reported in one line"

# Releases before macOS 27 export their one key unnamed (single-export).
fresh_home
echo 26.7.1 >"$state/macos"
touch "$state/single-export"
expect 0
contains log "sc_auth create-ctk-identity -l git -k p-256-ne -t none"
lacks log "create-ctk-identity -l hosts"
[ "$(cut -d'|' -f1 "$state/identities")" = git ] || fail "an earlier macOS got an identity other than git"
[ "$(cat "$handle")" = "stand-in handle for $fixtures/key1.pub" ] || fail "installed the wrong git handle"
[ ! -e "$hosts" ] || fail "an earlier macOS got a hosts handle"
contains stdout "  $key1"
lacks stdout "  $key2"
contains stdout "https://github.com/settings/ssh/new"
contains stdout "This Mac runs macOS 26.7.1, which exposes only one Secure Enclave key to"
contains stdout "SSH. The hosts key, for SSH logins to every other host, needs macOS 27 or"
contains stdout "export GIT_SSH_COMMAND=\"ssh -i $handle -o IdentitiesOnly=yes -o IdentityAgent=none -o SecurityKeyProvider=/usr/lib/ssh-keychain.dylib\""
[ ! -s "$work/stderr" ] || fail "success wrote to stderr"
ok "a macOS before 27 gets only the git identity and handle, and is told the hosts key needs macOS 27"

touch "$state/locked"
expect 0
lacks log "-K"
lacks log "create-ctk-identity"
contains stdout "  $key1"
contains stdout "needs macOS 27 or"
rm "$state/locked"
ok "on a macOS before 27, a rerun with the git handle matching only prints"

cp "$fixtures/key3.pub" "$handle.pub"
echo "old handle" >"$handle"
expect 0
contains log "-K"
[ "$(cat "$handle")" = "stand-in handle for $fixtures/key1.pub" ] || fail "did not replace a stale git handle"
[ ! -e "$hosts" ] || fail "an earlier macOS got a hosts handle"
ok "on a macOS before 27, a stale git handle is replaced from the unnamed export"

fresh_home
both_identities
echo 26.7.1 >"$state/macos"
expect 1
contains stderr "this Mac has a Secure Enclave hosts identity, but macOS 26.7.1 exposes only one Secure Enclave key to SSH"
contains stderr "(sc_auth delete-ctk-identity -h $hosts_hash) or update to macOS 27 or later, then rerun"
one_line_stderr
lacks log "create-ctk-identity"
lacks log "-K"
[ ! -e "$work/home/.ssh" ] || fail "a refused Mac got ~/.ssh"
ok "a macOS before 27 with a hosts identity is refused before anything is created or exported"

fresh_home
echo unknown >"$state/macos"
expect 1
contains stderr "cannot read the macOS version from sw_vers -productVersion, which printed unknown"
one_line_stderr
lacks log "list-ctk-identities"
ok "an unreadable macOS version is refused before anything is listed"

fresh_home
echo "git|$git_hash|$fixtures/key1.pub|Git - Café Mac - Secure Enclave" >"$state/identities"
expect 0
lacks log "create-ctk-identity -l git"
contains log "sc_auth create-ctk-identity -l hosts -k p-256-ne -t none"
contains stdout "  $key1"
contains stdout "  $key2"
ok "a Mac with only the git identity, any Common Name included, keeps it and gets a hosts identity"

fresh_home
echo "other-tool|ABCDEF|$fixtures/key2.pub|Other Tool" >"$state/identities"
expect 1
contains stderr "identities other than one each labeled git and hosts, and"
one_line_stderr
lacks log "create-ctk-identity"
lacks log "-K"
ok "another identity is refused before anything is created"

fresh_home
echo "git-personal|ABCDEF|$fixtures/key2.pub|Git - Personal Laptop - Secure Enclave" >"$state/identities"
expect 1
contains stderr "identities other than one each labeled git and hosts, and"
one_line_stderr
lacks log "create-ctk-identity"
ok "a key under the earlier git-personal label is refused like any other identity"

fresh_home
echo "git|AAAA|$fixtures/key1.pub|Git - One - Secure Enclave" >"$state/identities"
echo "git|BBBB|$fixtures/key2.pub|Git - Two - Secure Enclave" >>"$state/identities"
expect 1
contains stderr "identities other than one each labeled git and hosts, and"
one_line_stderr
lacks log "-K"
ok "a second git-labeled identity is refused"

fresh_home
touch "$state/list-fails"
expect 1
contains stderr "cannot list Secure Enclave identities (sc_auth: Error Domain=CryptoTokenKit Code=-25300 (stand-in list-ctk-identities failure)); make sc_auth list-ctk-identities work in this terminal, then rerun"
one_line_stderr
lacks log "create-ctk-identity"
ok "a failing sc_auth list is reported in one line with its error and a next step"

fresh_home
touch "$state/create-fails"
expect 1
contains stderr "cannot create the Secure Enclave git identity (sc_auth: Error Domain=CryptoTokenKit Code=-25300 (stand-in create-ctk-identity failure)); fix what sc_auth reports, then rerun"
one_line_stderr
[ ! -s "$state/identities" ] || fail "a failed create left an identity"
[ ! -e "$work/home/.ssh" ] || fail "a failed create created ~/.ssh"
ok "a failing sc_auth create is reported in one line with its error and a next step"

fresh_home
: >"$work/tmp-file"
tmpdir=$work/tmp-file
expect 1
unset tmpdir
contains stderr "cannot create a temporary directory ($work/tmp-file/secure-enclave-keys."
contains stderr ": Not a directory); set TMPDIR to a writable directory, then rerun"
one_line_stderr
ok "a temporary directory that cannot be created is reported in one line with its error and a next step"

fresh_home
: >"$work/home/.ssh"
expect 1
contains stderr "cannot create $work/home/.ssh ($work/home/.ssh: File exists); make $work/home/.ssh a directory you can write to, then rerun"
one_line_stderr
ok "a file in place of ~/.ssh is reported in one line with its error and a next step"

fresh_home
mkdir -m 500 "$work/home/.ssh"
expect 1
chmod 700 "$work/home/.ssh"
contains stderr "cannot install the handle at $handle ($handle.pub.new: Permission denied); make $work/home/.ssh writable, then rerun"
one_line_stderr
[ ! -e "$handle" ] || fail "an unwritable ~/.ssh got a handle"
ok "an unwritable ~/.ssh is reported in one line with its error and a next step"

fresh_home
both_identities
mkdir -m 000 "$work/home/.ssh"
expect 1
chmod 700 "$work/home/.ssh"
contains stderr "cannot install the handle at $handle ($handle.pub.new: Permission denied); make $work/home/.ssh writable, then rerun"
one_line_stderr
ok "a ~/.ssh that cannot be searched is reported in one line with its error and a next step"
