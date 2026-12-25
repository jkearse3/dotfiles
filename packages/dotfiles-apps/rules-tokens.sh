# shellcheck shell=bash
# `private_override` is set by `main` in `dotfiles-apps.sh`.
# shellcheck disable=SC2154

# The rules-tokens and rules-print commands of `dotfiles-apps.sh`, which
# `package.nix` places before it in the same script: they measure and print the
# agent rules file a blueprint installs, so a rule change's token cost and text
# are visible before it is activated.

# The Nix function rules_tokens_count applies to a Home Manager configuration:
# the rules file Claude Code loads and, in load order, each shared rule's ID and
# text. Codex and OpenCode render the same rules in the same order under
# different titles, so Claude's file stands for theirs.
# The same function reads the --base revision, so it falls back to the options'
# names before they were renamed, agents.sharedRules and agents.sharedRuleOrder,
# to measure a base older than the rename.
# shellcheck disable=SC2016 # Nix code: `${...}` is Nix interpolation.
rules_tokens_expression='cfg:
let
  rules = cfg.agents.rules or cfg.agents.sharedRules;
  ruleOrder = cfg.agents.ruleOrder or cfg.agents.sharedRuleOrder;
in
{
  file = cfg.home.file.".claude/CLAUDE.md".text;
  rules = map (id: {
    inherit id;
    text = builtins.readFile rules.${builtins.replaceStrings [ "shared/" ] [ "" ] id};
  }) ruleOrder;
}'

# Prints the reference token counts of the Claude Code rules file that Home
# Manager configuration `home_configuration_name` installs: the whole file and
# each shared rule. With `base_rev`, a jj revset naming one revision (a Git
# revision when jj does not manage the checkout), also counts the file as that revision
# renders it and the change from it to the working tree. Neither render builds
# or checks anything out. Prints a table, or with `is_json` set a JSON object.
# Counts use o200k_base, which approximates Claude's tokenizer, so changes are
# more trustworthy than absolute numbers. Exits 1 when the base revision does
# not resolve or a render fails.
rules_tokens() {
	local home_configuration_name=$1
	local base_rev=$2
	local is_json=$3

	local work
	work="$(mktemp -d)"
	# shellcheck disable=SC2064 # Expand now: `work` is gone when the trap runs.
	trap "rm -rf $(printf '%q' "$work")" EXIT

	rules_tokens_count . "$home_configuration_name" "$work/current" "the working tree" >"$work/current.json"

	local base_commit="" report
	if [[ -n $base_rev ]]; then
		base_commit="$(resolve_base_commit "$base_rev")"
		rules_tokens_count "git+file://$(revision_repository)?rev=$base_commit" "$home_configuration_name" \
			"$work/base" "base revision '$base_rev' ($base_commit)" >"$work/base.json"
		report="$(jq -n --slurpfile current "$work/current.json" --slurpfile base "$work/base.json" \
			--arg rev "$base_rev" --arg commit "$base_commit" "$rules_tokens_comparison")"
	else
		report="$(jq '{
			total: {current: .total},
			rules: [.rules[] | {id, current: .count}]
		}' "$work/current.json")"
	fi
	report="$(jq '{encoding: "o200k_base", file: ".claude/CLAUDE.md"} + .' <<<"$report")"

	if [[ -n $is_json ]]; then
		printf '%s\n' "$report"
	else
		print_rules_tokens "$report"
	fi
}

# Merges the current and base counts into the report's rules and totals. Rules
# keep the working tree's load order, followed by rules only the base has; a
# rule missing from one side has a null count there and counts as 0 in `delta`.
# shellcheck disable=SC2016 # jq code: `$name` is a jq variable.
rules_tokens_comparison='$current[0] as $c | $base[0] as $b
| ($c.rules | map({key: .id, value: .count}) | from_entries) as $current_counts
| ($b.rules | map({key: .id, value: .count}) | from_entries) as $base_counts
| {
	base: {rev: $rev, commit: $commit},
	total: {current: $c.total, base: $b.total, delta: ($c.total - $b.total)},
	rules: [
		([$c.rules[].id] + [$b.rules[].id | select($current_counts[.] == null)])[]
		| {
			id: .,
			current: $current_counts[.],
			base: $base_counts[.],
			delta: (($current_counts[.] // 0) - ($base_counts[.] // 0))
		}
	]
}'

# Renders the rules file of Home Manager configuration `home_configuration_name`
# from flake `flake_ref` and prints its counts as JSON, `{total, rules: [{id,
# count}]}`, keeping the rendered texts in `directory`. `source` names the
# flake in the error printed, with exit 1, when it does not render.
rules_tokens_count() {
	local flake_ref=$1
	local home_configuration_name=$2
	local directory=$3
	local source=$4

	local rendered
	rendered="$(rules_render "$flake_ref" "$home_configuration_name" "$source")" || exit 1

	mkdir -p "$directory"
	local files=("$directory/file") rule_count index
	jq -j .file <<<"$rendered" >"$directory/file"
	rule_count="$(jq '.rules | length' <<<"$rendered")"
	for ((index = 0; index < rule_count; index++)); do
		jq -j ".rules[$index].text" <<<"$rendered" >"$directory/$index"
		files+=("$directory/$index")
	done

	token-count --json "${files[@]}" | jq --argjson rendered "$rendered" '{
		total: .inputs[0].count,
		rules: [.inputs[1:] as $counts | $rendered.rules | to_entries[] | {id: .value.id, count: $counts[.key].count}]
	}'
}

# Prints, as JSON, the rules file and rules that Home Manager configuration
# `home_configuration_name` renders from flake `flake_ref`, as
# `rules_tokens_expression` shapes them. `source` names the flake in the error
# printed, with exit 1, when it does not render.
rules_render() {
	local flake_ref=$1
	local home_configuration_name=$2
	local source=$3

	if ! nix eval --json "${private_override[@]}" \
		"$flake_ref#homeConfigurations.\"$home_configuration_name\".config" \
		--apply "$rules_tokens_expression"; then
		echo "error: could not render the rules file from $source" >&2
		exit 1
	fi
}

# Prints the Claude Code rules file that Home Manager configuration
# `home_configuration_name` renders from the working tree, without building it.
rules_print() {
	local home_configuration_name=$1

	local rendered
	rendered="$(rules_render . "$home_configuration_name" "the working tree")" || exit 1
	jq -j .file <<<"$rendered"
}

# Prints the Git commit ID of revision `rev`: through jj, which must resolve it
# to exactly one revision, or through git when jj is missing or does not manage
# the checkout. Exits 1 when it does not resolve.
resolve_base_commit() {
	local rev=$1

	local commits
	if uses_jj; then
		if ! commits="$(jj log --color=never --no-graph -r "$rev" -T 'commit_id ++ "\n"')"; then
			echo "error: jj could not resolve --base '$rev'" >&2
			exit 1
		fi
		local commit_count
		commit_count="$(grep -c . <<<"$commits" || true)"
		if [[ $commit_count -ne 1 ]]; then
			echo "error: --base '$rev' must name exactly one revision; it names $commit_count" >&2
			exit 1
		fi
	elif ! commits="$(git rev-parse --verify --quiet "$rev^{commit}")"; then
		echo "error: git could not resolve --base '$rev'" >&2
		exit 1
	fi
	printf '%s\n' "$commits"
}

# Succeeds when jj is on PATH and manages the working directory's checkout.
uses_jj() {
	command -v jj >/dev/null && jj root >/dev/null 2>&1
}

# Prints the directory Nix should read base revisions from: the checkout that
# holds the repository's Git directory, which Nix reads in place, or the Git
# directory itself when it is bare. Nix copies a `.git` directory given
# directly in full into its cache, and a secondary jj workspace has no `.git`
# of its own.
revision_repository() {
	local git_dir
	if uses_jj; then
		git_dir="$(jj git root)"
	else
		git_dir="$(git rev-parse --path-format=absolute --git-common-dir)"
	fi
	if [[ ${git_dir##*/} == .git ]]; then
		printf '%s\n' "${git_dir%/.git}"
	else
		printf '%s\n' "$git_dir"
	fi
}

# Prints `report`, from rules_tokens, as a table: one row per rule in load order
# and a final row for the whole file, whose total also counts the title and the
# blank lines between rules.
print_rules_tokens() {
	local report=$1

	if jq -e 'has("base")' <<<"$report" >/dev/null; then
		jq -r '"Reference tokens (o200k_base, approximating Claude) in \(.file): base \(.base.rev) (\(.base.commit[0:12])) to working tree", ""' <<<"$report"
		printf '%8s %8s %7s  %s\n' base current delta rule
		jq -r '
			def cell: if . == null then "-" else tostring end;
			def signed: if . > 0 then "+\(.)" else tostring end;
			(.rules[] | [(.base | cell), (.current | cell), (.delta | signed), .id]),
			[(.total.base | tostring), (.total.current | tostring), (.total.delta | signed), "total (whole file)"]
			| @tsv
		' <<<"$report" | while IFS=$'\t' read -r base current delta rule; do
			printf '%8s %8s %7s  %s\n' "$base" "$current" "$delta" "$rule"
		done
	else
		jq -r '"Reference tokens (o200k_base, approximating Claude) in \(.file): working tree", ""' <<<"$report"
		printf '%8s  %s\n' tokens rule
		jq -r '(.rules[] | [.current, .id]), [.total.current, "total (whole file)"] | @tsv' <<<"$report" |
			while IFS=$'\t' read -r current rule; do
				printf '%8s  %s\n' "$current" "$rule"
			done
	fi
}
