#!/usr/bin/env bash

# Tests how rules-tokens resolves a base revision, which flakes it renders, and
# how it counts and compares the rendered rules, and what rules-print prints, with a stub `nix` that serves
# fixed renders: one for the working tree and another for any `?rev=` flake. It
# resolves revisions in a real colocated jj repository, made with `jj` from
# PATH, and in a plain Git repository with jj hidden from PATH. Expected counts
# come from `token-count` on the same texts. Usage: rules-tokens-test.sh
# <dotfiles-apps executable> <blueprint ID from the flake's inventory>
# <token-count executable>. Runs with HOME, XDG_CONFIG_HOME, and the jj config in
# a temporary directory.

set -uo pipefail

app=$1
blueprint_id=$2
token_count=$3

failures=0
work="$(mktemp -d)"
mkdir -p "$work/home" "$work/config/dotfiles" "$work/bin" "$work/texts"
export HOME="$work/home"
export XDG_CONFIG_HOME="$work/config"
export GIT_CEILING_DIRECTORIES="$work"
export JJ_CONFIG="$work/jj.toml"
unset DOTFILES_PRIVATE_LOCAL
printf '%s\n' "$blueprint_id" >"$XDG_CONFIG_HOME/dotfiles/blueprint-id"
printf '[user]\nname = "Test"\nemail = "test@example.com"\n' >"$JJ_CONFIG"

# The working tree keeps one rule and adds another; the base revision has the
# kept rule's older text and a rule the working tree removed.
printf '# Title\n\nalpha beta gamma\n\nnew rule text\n' >"$work/texts/current-file"
printf 'alpha beta gamma\n' >"$work/texts/current-kept"
printf 'new rule text\n' >"$work/texts/current-added"
printf '# Title\n\nalpha\n\nremoved rule with more words in it\n' >"$work/texts/base-file"
printf 'alpha\n' >"$work/texts/base-kept"
printf 'removed rule with more words in it\n' >"$work/texts/base-removed"
jq -n --rawfile file "$work/texts/current-file" --rawfile kept "$work/texts/current-kept" \
	--rawfile added "$work/texts/current-added" \
	'{file: $file, rules: [{id: "shared/kept", text: $kept}, {id: "shared/added", text: $added}]}' \
	>"$work/current-render.json"
jq -n --rawfile file "$work/texts/base-file" --rawfile kept "$work/texts/base-kept" \
	--rawfile removed "$work/texts/base-removed" \
	'{file: $file, rules: [{id: "shared/kept", text: $kept}, {id: "shared/removed", text: $removed}]}' \
	>"$work/base-render.json"

# Prints the token count of one of the texts above.
count_of() {
	"$token_count" --json "$work/texts/$1" | jq .total
}

# A stub `nix` logs each call's flake reference (the `--apply` expression spans
# lines) as one line, fails when STUB_NIX_FAIL is set, and prints the base
# render for a `?rev=` flake and the working tree's otherwise.
nix_log="$work/nix.log"
cat >"$work/bin/nix" <<EOF
#!/usr/bin/env bash
for arg; do
	[[ \$arg != *"#homeConfigurations."* ]] || echo "\$arg" >>"$nix_log"
done
[[ -z \${STUB_NIX_FAIL-} ]] || exit 1
if [[ "\$*" == *"?rev="* ]]; then
	cat "$work/base-render.json"
else
	cat "$work/current-render.json"
fi
EOF
chmod +x "$work/bin/nix"

# A colocated jj repository with two described revisions below an empty @.
repo="$work/repo"
mkdir -p "$repo/flake/blueprints"
touch "$repo/flake.nix" "$repo/flake/blueprints/default.nix"
(cd "$repo" && jj git init --colocate --quiet && jj commit --quiet -m "first" && echo change >"$repo/flake.nix" && jj commit --quiet -m "second")
parent_commit="$(jj -R "$repo" log -r @- --no-graph -T commit_id)"

# Runs the app from `directory` with the remaining arguments, PATH starting
# with the stub `nix`, and records its exit status in `status`, its standard
# output in `output`, and its standard error in `errors`. The nix log restarts
# with each run.
run_app() {
	local directory=$1
	shift
	: >"$nix_log"
	output="$(cd "$directory" && PATH="$work/bin:$PATH" "$app" "$@" 2>"$work/stderr")"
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

# Checks that the last run exited with `expected_status` and printed a line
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

run_app "$repo" rules-tokens --help
expect "--help prints the rules-tokens usage" 0 "usage: nix run .#rules-tokens"

run_app "$repo" rules-tokens --base
expect "--base without a revision exits 2" 2 "--base requires a revision"

run_app "$repo" rules-tokens --allow-worktree
expect "rules-tokens rejects options of other commands" 2 "rules-tokens does not accept '--allow-worktree'"

run_app "$repo" rules-tokens --json
expect "without --base, rules-tokens succeeds" 0 '"encoding"'
expect_equal "without --base, only the working tree renders" "1" "$(grep -c . "$nix_log")"
expect_equal "the working tree renders from the flake in ." ".#homeConfigurations." "$(head -c 21 "$nix_log")"
expect_equal "without --base, the report has no base" "false" "$(jq 'has("base")' <<<"$output")"
expect_equal "the total counts the whole rendered file" "$(count_of current-file)" "$(jq .total.current <<<"$output")"
expect_equal "rules are counted in load order" \
	"shared/kept=$(count_of current-kept) shared/added=$(count_of current-added)" \
	"$(jq -r '[.rules[] | "\(.id)=\(.current)"] | join(" ")' <<<"$output")"
expect_equal "--json prints only JSON on standard output" "object" "$(jq -r type <<<"$output" 2>&1)"

run_app "$repo" rules-tokens --base @- --json
expect "--base @- succeeds" 0 '"base"'
expect_equal "the base renders from the parent commit without a checkout" \
	"git+file://$(realpath "$repo")?rev=$parent_commit#homeConfigurations." \
	"$(sed -n 2p "$nix_log" | grep -o "^git+file://[^#]*#homeConfigurations\.")"
expect_equal "the report names the base revision and commit" "@- $parent_commit" "$(jq -r '"\(.base.rev) \(.base.commit)"' <<<"$output")"
expect_equal "the total compares both files" \
	"$(count_of base-file) $(count_of current-file) $(($(count_of current-file) - $(count_of base-file)))" \
	"$(jq -r '"\(.total.base) \(.total.current) \(.total.delta)"' <<<"$output")"
expect_equal "rules compare by ID, base-only rules last" \
	"shared/kept $(count_of base-kept) $(count_of current-kept) $(($(count_of current-kept) - $(count_of base-kept)));shared/added null $(count_of current-added) $(count_of current-added);shared/removed $(count_of base-removed) null -$(count_of base-removed)" \
	"$(jq -r '[.rules[] | "\(.id) \(.base) \(.current) \(.delta)"] | join(";")' <<<"$output")"

run_app "$repo" rules-tokens --base @-
expect "the table labels counts as approximate" 0 "Reference tokens (o200k_base, approximating Claude)"
expect "the table shows a removed rule's delta" 0 "-$(count_of base-removed)  shared/removed"
expect "the table ends with the whole file's total" 0 "total (whole file)"
expect_equal "the selected blueprint goes to standard error" "" "$(grep 'Selected blueprint' <<<"$output")"

run_app "$repo" rules-tokens --base 'all()'
expect "a base naming several revisions exits 1" 1 "--base 'all()' must name exactly one revision; it names"

run_app "$repo" rules-tokens --base 'none()'
expect "a base naming no revision exits 1" 1 "--base 'none()' must name exactly one revision; it names 0"

run_app "$repo" rules-tokens --base no-such-revision
expect "an unknown base exits 1" 1 "jj could not resolve --base 'no-such-revision'"

STUB_NIX_FAIL=1 run_app "$repo" rules-tokens
expect "a failed render exits 1" 1 "could not render the rules file from the working tree"

run_app "$repo" rules-print --help
expect "--help prints the rules-print usage" 0 "usage: nix run .#rules-print"

run_app "$repo" rules-print --base @-
expect "rules-print rejects --base" 2 "rules-print does not accept '--base'"

run_app "$repo" rules-print
expect_equal "rules-print succeeds" "0" "$status"
expect_equal "rules-print prints only the rendered file" "$(<"$work/texts/current-file")" "$output"
expect_equal "rules-print renders from the flake in ." ".#homeConfigurations." "$(head -c 21 "$nix_log")"

STUB_NIX_FAIL=1 run_app "$repo" rules-print
expect "a failed rules-print render exits 1" 1 "could not render the rules file from the working tree"

# Outside jj, git resolves the base; jj is hidden by leaving only the stub
# `nix` and the app's own runtime inputs on PATH.
git_repo="$work/git-repo"
mkdir -p "$git_repo/flake/blueprints"
touch "$git_repo/flake.nix" "$git_repo/flake/blueprints/default.nix"
git -C "$git_repo" init --quiet
git -C "$git_repo" -c user.name=Test -c user.email=test@example.com commit --quiet --allow-empty -m first
git -C "$git_repo" -c user.name=Test -c user.email=test@example.com commit --quiet --allow-empty -m second
git_parent="$(git -C "$git_repo" rev-parse HEAD~1)"
: >"$nix_log"
output="$(cd "$git_repo" && PATH="$work/bin" "$app" rules-tokens --base HEAD~1 --json 2>"$work/stderr")"
status=$?
errors="$(<"$work/stderr")"
expect "without jj, git resolves the base" 0 "\"commit\": \"$git_parent\""
expect_equal "without jj, the base renders from the checkout" \
	"git+file://$(realpath "$git_repo")?rev=$git_parent#homeConfigurations." \
	"$(sed -n 2p "$nix_log" | grep -o "^git+file://[^#]*#homeConfigurations\.")"

if [[ $failures -ne 0 ]]; then
	echo "$failures case(s) failed" >&2
	exit 1
fi
