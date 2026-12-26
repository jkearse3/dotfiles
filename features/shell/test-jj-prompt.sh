#!/usr/bin/env bash
set -euo pipefail

# Render through Starship so that the VCS selector and the helper run together.
check_prompt() {
	local expected=$1 actual
	actual=$(starship prompt | sed -E $'s/\x1b\\[[0-9;]*m//g')
	if [[ $actual != *"$expected"* ]]; then
		printf 'Expected %s in prompt: %s\n' "$expected" "$actual" >&2
		exit 1
	fi
}

jj git init --no-colocate repo
cd repo
jj bookmark create '"a,b"' beta
id=$(jj log -r @ --no-graph -T 'change_id.shortest(8)')
check_prompt "on a,b(+1b) $id"

jj new -m middle
middle=$(jj log -r @ --no-graph -T change_id)
jj new -m tip
check_prompt 'on a,b(+1b) ↑2 '

# A descendant wins even when an ancestor is just as close.
jj bookmark create topic
jj edit "$middle"
check_prompt 'on topic ↓1 '

# Rendering must not snapshot an edit into the recorded change.
before=$(jj op log --ignore-working-copy --limit 1 --no-graph -T id)
echo edit >file
check_prompt 'on topic ↓1 '
after=$(jj op log --ignore-working-copy --limit 1 --no-graph -T id)
if [[ $before != "$after" ]]; then
	echo "Prompt changed the recorded working copy" >&2
	exit 1
fi
