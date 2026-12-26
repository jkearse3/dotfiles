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
id=$(jj log -r @ --no-graph -T 'change_id.shortest(8)')
check_prompt "repo $id"

jj bookmark create '"a,b"' beta
check_prompt "on a,b(+1b) $id"

echo base >file
jj new -m middle
middle=$(jj log -r @ --no-graph -T change_id)
jj new -m tip
check_prompt 'on a,b(+1b) ↑2 '

# A descendant wins even when an ancestor is just as close.
jj bookmark create topic
jj edit "$middle"
check_prompt 'on topic ↓1 '

# Keep Git's notice of an edit without showing HEAD or snapshotting the edit.
id=$(jj log -r @ --no-graph -T 'change_id.shortest(8)')
parent=$(jj log -r @- --no-graph -T 'commit_id.short(7)')
jj git colocation enable
before=$(jj op log --ignore-working-copy --limit 1 --no-graph -T id)
echo edit >file
check_prompt "repo on topic ↓1 $id [!]"
after=$(jj op log --ignore-working-copy --limit 1 --no-graph -T id)
if [[ $before != "$after" ]]; then
	echo "Prompt changed the recorded working copy" >&2
	exit 1
fi

# The same detached checkout without jj still shows the Git commit.
mkdir ../git-only
cp -R .git file ../git-only/
cd ../git-only
check_prompt "on  HEAD ($parent) [!]"

# An outer jj workspace must not hide a nested Git checkout's revision.
cd ..
mv git-only repo/nested
cd repo/nested
check_prompt "nested on  HEAD ($parent) [!]"
mkdir subdir
cd subdir
check_prompt "subdir on  HEAD ($parent) [!]"

cd ../..
ln -s nested/subdir link
cd link
check_prompt "link on  HEAD ($parent) [!]"
