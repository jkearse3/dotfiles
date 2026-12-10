#!/usr/bin/env bash

# Tests what blueprint-diff evaluates, builds, and reports, with a stub `nix`
# that serves fixed derivations and builds: the base revision's for any `?rev=`
# flake and the working tree's otherwise. It resolves revisions in a real
# colocated jj repository, made with `jj` from PATH. Usage:
# blueprint-diff-test.sh <dotfiles-apps executable> <blueprint ID from the
# flake's inventory> <its home configuration name> <its darwin configuration
# name>. Runs with HOME, XDG_CONFIG_HOME, and the jj config in a temporary
# directory.

set -uo pipefail

app=$1
blueprint_id=$2
home_name=$3
darwin_name=$4

failures=0
work="$(mktemp -d)"
mkdir -p "$work/home" "$work/config" "$work/bin"
export HOME="$work/home"
export XDG_CONFIG_HOME="$work/config"
export GIT_CEILING_DIRECTORIES="$work"
export JJ_CONFIG="$work/jj.toml"
unset DOTFILES_PRIVATE_LOCAL
printf '[user]\nname = "Test"\nemail = "test@example.com"\n' >"$JJ_CONFIG"

# Builds a fake output in `directory`: `files_directory` holding `files` (each
# `path=content`), an `activate` script, and a `packages_link` link.
make_output() {
	local directory=$1
	local files_directory=$2
	local packages_link=$3
	local activate=$4
	shift 4
	mkdir -p "$directory/$files_directory" "$directory/$packages_link-target"
	ln -s "$directory/$packages_link-target" "$directory/$packages_link"
	printf '%s\n' "$activate" >"$directory/activate"
	local file
	for file; do
		mkdir -p "$(dirname "$directory/$files_directory/${file%%=*}")"
		printf '%s\n' "${file#*=}" >"$directory/$files_directory/${file%%=*}"
	done
}

# The base and current home outputs differ in one file's content, one added
# and one removed file, the ignored fonts-version file, PATH's order, and the activate
# script's store hashes and one line. The darwin outputs differ in casks and
# one launchd plist, and another plist differs only in store hashes.
hash_a=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
hash_b=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
make_output "$work/out/base-home" home-files home-path "run /nix/store/$hash_a-x
old line" \
	".config/kept=same" ".config/changed=old" ".config/removed=gone" "Library/Fonts/.home-manager-fonts-version=1"
make_output "$work/out/current-home" home-files home-path "run /nix/store/$hash_b-x
new line" \
	".config/kept=same" ".config/changed=new" ".config/added=here" "Library/Fonts/.home-manager-fonts-version=2"
make_output "$work/out/base-system" etc sw "run /nix/store/$hash_a-y" "zshrc=same"
make_output "$work/out/current-system" etc sw "run /nix/store/$hash_b-y" "zshrc=same"
mkdir -p "$work/out/base-system/Library/LaunchDaemons" "$work/out/current-system/Library/LaunchDaemons"
printf '/nix/store/%s-system\n' "$hash_a" >"$work/out/base-system/Library/LaunchDaemons/same.plist"
printf '/nix/store/%s-system\n' "$hash_b" >"$work/out/current-system/Library/LaunchDaemons/same.plist"
for side in base current; do
	mkdir -p "$work/out/$side-home/home-path-target/etc/profile.d"
done
echo 'PATH=a:b' >"$work/out/base-home/home-path-target/etc/profile.d/hm-session-vars.sh"
echo 'PATH=b:a' >"$work/out/current-home/home-path-target/etc/profile.d/hm-session-vars.sh"
echo old >"$work/out/base-system/Library/LaunchDaemons/changed.plist"
echo new >"$work/out/current-system/Library/LaunchDaemons/changed.plist"

# Writes `content` to `bin/name` in the target of profile link `profile`.
make_bin() {
	local profile=$1
	local name=$2
	local content=$3
	mkdir -p "$profile-target/bin"
	printf '%s\n' "$content" >"$profile-target/bin/$name"
}

# Each profile's bin/ holds a launcher whose script changed and one that
# differs only in store hashes.
for side in base current; do
	hash=$hash_a
	[[ $side == base ]] || hash=$hash_b
	make_bin "$work/out/$side-home/home-path" launcher "exec /nix/store/$hash-x/bin/x --$side"
	make_bin "$work/out/$side-home/home-path" same-launcher "exec /nix/store/$hash-x/bin/x"
	make_bin "$work/out/$side-system/sw" launcher "exec /nix/store/$hash-y/bin/y --$side"
done

# Home outputs under `$work/out-bin` differ only in one launcher's script, as
# a wrapper rebuilt without a version change does.
make_output "$work/out-bin/base-home" home-files home-path "run" ".config/kept=same"
make_output "$work/out-bin/current-home" home-files home-path "run" ".config/kept=same"
make_bin "$work/out-bin/base-home/home-path" launcher "exec x --old"
make_bin "$work/out-bin/current-home/home-path" launcher "exec x --new"

# A stub `nix` logs each call's arguments as one line and fails when
# STUB_NIX_FAIL is set. It serves:
# - `eval … #homeConfigurations` / `#darwinConfigurations`: each side's
#   derivation map from `$work/derivations/<base|current>-<home|system>.json`;
# - `eval … .config.homebrew`: each side's Homebrew packages;
# - `build`: each side's fake output, under STUB_OUTPUTS when it is set and
#   `$work/out` otherwise;
# - `store diff-closures`: one fixed line, or nothing when STUB_OUTPUTS is set.
mkdir -p "$work/derivations"
nix_log="$work/nix.log"
cat >"$work/bin/nix" <<EOF
#!/usr/bin/env bash
echo "\$*" >>"$nix_log"
[[ -z \${STUB_NIX_FAIL-} ]] || exit 1
side=current
[[ "\$*" != *"?rev="* ]] || side=base
outputs=\${STUB_OUTPUTS:-$work/out}
case "\$*" in
"store diff-closures"*) [[ -n \${STUB_OUTPUTS-} ]] || echo "example: 1.0 → 2.0" ;;
*"#homeConfigurations --apply"*) cat "$work/derivations/\$side-home.json" ;;
*"#darwinConfigurations --apply"*) cat "$work/derivations/\$side-system.json" ;;
*".config.homebrew"*)
	if [[ \$side == base ]]; then
		echo '{"taps":[],"brews":["kept"],"casks":["kept","old-cask"]}'
	else
		echo '{"taps":["new/tap"],"brews":["kept"],"casks":["kept","new-cask"]}'
	fi
	;;
build*activationPackage*) echo "\$outputs/\$side-home" ;;
build*) echo "\$outputs/\$side-system" ;;
esac
EOF
chmod +x "$work/bin/nix"

# Writes the derivation maps: the home configuration's derivation is `home`
# on the base side and `home_current` on the working tree's; likewise
# `system` and `system_current`. An empty value leaves the configuration out.
set_derivations() {
	local home=$1 home_current=$2 system=$3 system_current=$4
	local side value kind name
	for side in base current; do
		for kind in home system; do
			name=$home_name
			[[ $kind == home ]] || name=$darwin_name
			value=$home
			[[ $kind == system ]] && value=$system
			[[ $side == current && $kind == home ]] && value=$home_current
			[[ $side == current && $kind == system ]] && value=$system_current
			if [[ -n $value ]]; then
				jq -n --arg name "$name" --arg value "$value" '{($name): $value}'
			else
				echo '{}'
			fi >"$work/derivations/$side-$kind.json"
		done
	done
}

# A colocated jj repository with two described revisions below an empty @.
repo="$work/repo"
mkdir -p "$repo/flake/blueprints"
touch "$repo/flake.nix" "$repo/flake/blueprints/default.nix"
(cd "$repo" && jj git init --colocate --quiet && jj commit --quiet -m "first" && echo change >"$repo/flake.nix" && jj commit --quiet -m "second")
parent_commit="$(jj -R "$repo" log -r @- --no-graph -T commit_id)"

# Runs the app from the repository with the given arguments, PATH starting
# with the stub `nix`, and records its exit status in `status`, its standard
# output in `output`, and its standard error in `errors`. The nix log restarts
# with each run.
run_app() {
	: >"$nix_log"
	output="$(cd "$repo" && PATH="$work/bin:$PATH" "$app" "$@" 2>"$work/stderr")"
	status=$?
	errors="$(<"$work/stderr")"
}

# Checks that `actual` equals `expected`.
expect_equal() {
	local name=$1
	local expected=$2
	local actual=$3
	if [[ $actual == "$expected" ]]; then
		echo "ok - $name"
	else
		echo "not ok - $name: expected '$expected', got '$actual'" >&2
		failures=$((failures + 1))
	fi
}

# Checks that the last run exited with `expected_status` and printed text
# containing `expected_text` on either stream.
expect() {
	local name=$1
	local expected_status=$2
	local expected_text=$3
	if [[ $status -eq $expected_status && "$output$errors" == *"$expected_text"* ]]; then
		echo "ok - $name"
	else
		echo "not ok - $name: status $status, output:" >&2
		printf '%s\n%s\n' "$output" "$errors" >&2
		failures=$((failures + 1))
	fi
}

run_app blueprint-diff --help
expect "--help prints the blueprint-diff usage" 0 "usage: nix run .#blueprint-diff"

run_app blueprint-diff
expect "blueprint-diff without --base exits 2" 2 "blueprint-diff requires --base"

run_app blueprint-diff --base @- --json
expect "blueprint-diff rejects options of other commands" 2 "blueprint-diff does not accept '--json'"

set_derivations same same same same
run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "unchanged derivations exit 0" 0 "== $blueprint_id / home: unchanged"
expect "the darwin side is compared too" 0 "== $blueprint_id / darwin: unchanged"
expect_equal "unchanged derivations build nothing" "0" "$(grep -c '^build' "$nix_log")"
expect_equal "the base evaluates from the parent commit without a checkout" \
	"git+file://$(realpath "$repo")?rev=$parent_commit#homeConfigurations" \
	"$(grep -o "git+file://[^ ]*#homeConfigurations" "$nix_log" | head -1)"

set_derivations old new old new
run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "changed derivations exit 1" 1 "== $blueprint_id / home: changed"
expect "a file whose content changed is marked ~" 1 "  ~ home-files/.config/changed"
expect "an added file is marked +" 1 "  + home-files/.config/added"
expect "a removed file is marked -" 1 "  - home-files/.config/removed"
expect "a reordered PATH is marked ~" 1 "  ~ home-path/etc/profile.d/hm-session-vars.sh"
expect_equal "unchanged and ignored files are not listed" "" "$(grep -E 'kept|fonts-version' <<<"$output")"
expect "the activate diff shows the changed line" 1 "+new line"
expect_equal "store hashes do not show in the activate diff" "" "$(grep -E "$hash_a|$hash_b" <<<"$output")"
expect "package changes come from diff-closures" 1 "  example: 1.0 → 2.0"
expect "an added cask is listed" 1 "  + cask new-cask"
expect "a removed cask is listed" 1 "  - cask old-cask"
expect "an added tap is listed" 1 "  + tap new/tap"
expect_equal "an unchanged brew is not listed" "" "$(grep 'brew kept' <<<"$output")"
expect "a changed launchd plist is marked ~" 1 "  ~ Library/LaunchDaemons/changed.plist"
expect_equal "a file differing only in store hashes is not listed" "" "$(grep same.plist <<<"$output")"
expect_equal "an unchanged etc file is not listed" "" "$(grep zshrc <<<"$output")"
expect "a changed home launcher is marked ~" 1 "  ~ home-path/bin/launcher"
expect "a changed system launcher is marked ~" 1 "  ~ sw/bin/launcher"
expect_equal "a launcher differing only in store hashes is not listed" "" "$(grep same-launcher <<<"$output")"

set_derivations same new same same
STUB_OUTPUTS="$work/out-bin" run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "a rebuilt configuration differing only in a launcher exits 1" 1 "== $blueprint_id / home: changed"

set_derivations "" new same same
run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "a configuration only the working tree has is added" 1 "== $blueprint_id / home: added"

set_derivations old "" same same
run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "a configuration only the base has is removed" 1 "== $blueprint_id / home: removed"

set_derivations "" "" same same
run_app blueprint-diff --base @- --blueprint "$blueprint_id"
expect "a configuration neither side has exits 2" 2 "neither the base nor the working tree defines home configuration"

run_app blueprint-diff --base @- --blueprint no-such-blueprint
expect "an unknown blueprint exits 2" 2 "unknown blueprint 'no-such-blueprint'"

run_app blueprint-diff --base no-such-revision
expect "an unknown base exits 2" 2 "jj could not resolve --base 'no-such-revision'"

STUB_NIX_FAIL=1 run_app blueprint-diff --base @-
expect "a failed evaluation exits 2" 2 "could not evaluate the home configurations of base revision '@-'"

if [[ $failures -ne 0 ]]; then
	echo "$failures case(s) failed" >&2
	exit 1
fi
