#!/usr/bin/env bash

set -euo pipefail

denied=$1
jj_shim=$2
probe=$3
git_askpass=$4
ssh_askpass=$5
real_jj=$6
cat_path=$7
python=$8
ssh_add=$9
ssh_agent=${10}
ssh_keygen=${11}
real_git=${12}
git_shim=${13}
zsh=${14}
workdir=$(mktemp -d)
test_ssh_agent_pid=

cleanup() {
	if [[ -n $test_ssh_agent_pid ]]; then
		kill "$test_ssh_agent_pid" 2>/dev/null || true
	fi
	rm -rf "$workdir"
}
trap cleanup EXIT
mkdir -p "$workdir/home/.config"

# Start like a GUI client, before nix-darwin has initialized the shell.
echo 'export PATH=/usr/bin:/bin' >"$workdir/home/.zshenv"
# shellcheck disable=SC2016
env -u __NIX_DARWIN_SET_ENVIRONMENT_DONE -u __ETC_ZSHENV_SOURCED \
	HOME="$workdir/home" ZDOTDIR="$workdir/home" PATH=/usr/bin:/bin \
	"$probe" "$zsh" -c '
		[[ "$(command -v git)" == "$1" && "$(command -v jj)" == "$2" ]]
	' zsh "$git_shim" "$jj_shim"

# The probe's child shell expands the policy variables after the wrapper exports them.
# shellcheck disable=SC2016
HOME="$workdir/home" \
	XDG_CONFIG_HOME="$workdir/home/.config" \
	GIT_CONFIG_GLOBAL=/dev/null \
	EDITOR=preserved-editor \
	VISUAL=preserved-visual \
	CI=preserved-ci \
	GIT_SSH_COMMAND=preserved-git-ssh-command \
	PATH=preserved-path \
	"$probe" "$BASH" -c '
	set -euo pipefail
	denied=$1
	jj_shim=$2
	git_askpass=$3
	ssh_askpass=$4
	cat_path=$5
	git_shim=$6
	policy_path="${git_shim%/*}:${jj_shim%/*}:${denied%/*}"

	[[ "$JJ_EDITOR" == "$denied jj editor" ]]
	[[ "$GIT_EDITOR" == "$denied git editor" ]]
	[[ "$GIT_SEQUENCE_EDITOR" == "$denied git sequence-editor" ]]
	[[ "$GIT_ASKPASS" == "$git_askpass" ]]
	[[ "$SSH_ASKPASS" == "$ssh_askpass" ]]
	[[ "$SSH_ASKPASS_REQUIRE" == force ]]
	[[ "$GIT_TERMINAL_PROMPT" == 0 ]]
	[[ "$JJ_PAGER" == "$cat_path" ]]
	[[ "$GIT_PAGER" == "$cat_path" ]]
	[[ "$PAGER" == "$cat_path" ]]
	[[ "$EDITOR" == preserved-editor ]]
	[[ "$VISUAL" == preserved-visual ]]
	[[ "$CI" == preserved-ci ]]
	[[ "$GIT_SSH_COMMAND" == preserved-git-ssh-command ]]
	[[ "$PATH" == "$policy_path:preserved-path" ]]
	[[ "$(command -v agent-interactive-denied)" == "$denied" ]]
	[[ "$(command -v jj)" == "$jj_shim" ]]
	[[ "$(command -v git)" == "$git_shim" ]]
	[[ -z "$(command -v cat || true)" ]]
' bash "$denied" "$jj_shim" "$git_askpass" "$ssh_askpass" "$cat_path" "$git_shim"

status=0
"$ssh_askpass" 'credential-looking prompt: secret' >"$workdir/ssh-stdout" 2>"$workdir/ssh-stderr" || status=$?
[[ $status -eq 1 ]]
[[ ! -s "$workdir/ssh-stdout" ]]
grep -Fq 'blocked ssh askpass in a coding-agent session' "$workdir/ssh-stderr"

status=0
SSH_ASKPASS_PROMPT=confirm "$ssh_askpass" 'Allow use of key?' >"$workdir/ssh-stdout" 2>"$workdir/ssh-stderr" || status=$?
[[ $status -eq 1 ]]
[[ ! -s "$workdir/ssh-stdout" ]]
grep -Fq 'blocked ssh askpass in a coding-agent session' "$workdir/ssh-stderr"

# ssh marks a notification that needs no answer with SSH_ASKPASS_PROMPT=none.
status=0
SSH_ASKPASS_PROMPT=none "$ssh_askpass" 'Confirm user presence for key ECDSA-SK SHA256:test' >"$workdir/ssh-stdout" 2>"$workdir/ssh-stderr" || status=$?
[[ $status -eq 0 ]]
[[ ! -s "$workdir/ssh-stdout" ]]
[[ ! -s "$workdir/ssh-stderr" ]]

status=0
"$git_askpass" 'credential-looking prompt: secret' >"$workdir/git-stdout" 2>"$workdir/git-stderr" || status=$?
[[ $status -eq 1 ]]
[[ ! -s "$workdir/git-stdout" ]]
grep -Fq 'blocked git askpass in a coding-agent session' "$workdir/git-stderr"

run_under_pty() {
	"$python" - "$@" <<'PY'
import errno
import os
import pty
import select
import signal
import sys
import time


timeout_seconds = float(sys.argv[1])
argv = sys.argv[2:]
pid, descriptor = pty.fork()
if pid == 0:
    os.execv(argv[0], argv)

output = []
status = None
timed_out = False
deadline = time.monotonic() + timeout_seconds
while status is None:
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        timed_out = True
        try:
            os.killpg(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        _, status = os.waitpid(pid, 0)
        break

    readable, _, _ = select.select([descriptor], [], [], min(remaining, 0.1))
    if readable:
        try:
            chunk = os.read(descriptor, 4096)
        except OSError as error:
            if error.errno != errno.EIO:
                raise
        else:
            if chunk:
                output.append(chunk)

    waited_pid, waited_status = os.waitpid(pid, os.WNOHANG)
    if waited_pid == pid:
        status = waited_status

while select.select([descriptor], [], [], 0)[0]:
    try:
        chunk = os.read(descriptor, 4096)
    except OSError as error:
        if error.errno == errno.EIO:
            break
        raise
    if not chunk:
        break
    output.append(chunk)

os.close(descriptor)
sys.stdout.buffer.write(b"".join(output))
sys.exit(124 if timed_out else os.waitstatus_to_exitcode(status))
PY
}

"$ssh_keygen" -q -t ed25519 -N '' -f "$workdir/agent-key"
"$ssh_keygen" -q -t ed25519 -N test-passphrase -f "$workdir/encrypted-key"
eval "$("$ssh_agent" -a "$workdir/agent.sock" -s)" >/dev/null
test_ssh_agent_pid=$SSH_AGENT_PID

run_under_pty 10 "$probe" "$ssh_add" "$workdir/agent-key" >"$workdir/ssh-agent-add-output"
if grep -Fq 'blocked ssh askpass in a coding-agent session' "$workdir/ssh-agent-add-output"; then
	exit 1
fi
"$ssh_add" -l >/dev/null

status=0
run_under_pty 10 "$probe" "$ssh_add" "$workdir/encrypted-key" \
	>"$workdir/ssh-agent-denied-output" || status=$?
[[ $status -ne 0 ]]
[[ $status -ne 124 ]]
grep -Fq 'blocked ssh askpass in a coding-agent session' "$workdir/ssh-agent-denied-output"

run_agent() {
	HOME="$workdir/home" \
		XDG_CONFIG_HOME="$workdir/home/.config" \
		GIT_CONFIG_GLOBAL=/dev/null \
		"$probe" "$@"
}

expect_agent_failure() {
	local expected=$1
	shift

	local status=0
	run_agent "$@" >"$workdir/stdout" 2>"$workdir/stderr" || status=$?
	[[ $status -ne 0 ]]
	grep -Fq -- "$expected" "$workdir/stderr"
}

git_repo="$workdir/git-repo"
run_agent git init -q "$git_repo"
run_agent git -C "$git_repo" config user.name 'Test User'
run_agent git -C "$git_repo" config user.email test@example.com
printf 'initial\n' >"$git_repo/tracked"
run_agent git -C "$git_repo" add tracked
expect_agent_failure 'blocked git editor in a coding-agent session' git -C "$git_repo" commit
run_agent git -C "$git_repo" commit -q -m initial
printf 'second\n' >>"$git_repo/tracked"
run_agent git -C "$git_repo" commit -q -am second
expect_agent_failure 'blocked git sequence-editor in a coding-agent session' \
	git -C "$git_repo" rebase -i --root
expect_agent_failure 'blocked git askpass in a coding-agent session' \
	bash -c 'printf "protocol=https\\nhost=example.invalid\\n\\n" | git credential fill'

shim_version=$(run_agent jj --version)
real_version=$("$real_jj" --version)
[[ $shim_version == "$real_version" ]]
shim_status=0
real_status=0
run_agent jj agent-policy-invalid-command >/dev/null 2>&1 || shim_status=$?
"$real_jj" agent-policy-invalid-command >/dev/null 2>&1 || real_status=$?
[[ $shim_status -eq $real_status ]]
[[ $shim_status -ne 0 ]]

jj_repo="$workdir/jj-repo"
run_agent git init -q "$jj_repo"
run_agent git -C "$jj_repo" config user.name 'Test User'
run_agent git -C "$jj_repo" config user.email test@example.com
printf 'initial\n' >"$jj_repo/tracked"
run_agent git -C "$jj_repo" add tracked
run_agent git -C "$jj_repo" commit -q -m initial
run_agent jj git init --colocate "$jj_repo"
diff_editor=$(run_agent jj -R "$jj_repo" config get ui.diff-editor)
merge_editor=$(run_agent jj -R "$jj_repo" config get ui.merge-editor)
[[ $diff_editor == *"$denied"*diff-editor* ]]
[[ $merge_editor == *"$denied"*merge-editor* ]]
expect_agent_failure 'blocked jj editor in a coding-agent session' jj -R "$jj_repo" describe
printf 'changed\n' >"$jj_repo/tracked"
expect_agent_failure 'blocked jj diff-editor in a coding-agent session' jj -R "$jj_repo" diffedit

# Reproduces an agent abandoning other workspaces' working-copy commits through
# a revset rooted at trunk. `other` sits on trunk with a bookmark; `stacked`
# builds on the agent's stack, which must stay mutable for the agent.
mkdir -p "$workdir/home/.config/jj"
cat >"$workdir/home/.config/jj/config.toml" <<'TOML'
user.name = "Test User"
user.email = "test@example.com"
revset-aliases."trunk()" = "present(main)"
TOML
workspaces="$workdir/workspaces"
mkdir -p "$workspaces"
in_workspace() {
	local name=$1
	shift
	run_agent jj --quiet -R "$workspaces/$name" "$@"
}
expect_workspace_failure() {
	local expected=$1 name=$2
	shift 2
	expect_agent_failure "$expected" jj -R "$workspaces/$name" "$@"
}
change_id() {
	in_workspace "$1" log --no-graph -r "$2" -T 'change_id'
}

run_agent jj --quiet git init "$workspaces/default"
printf 'base\n' >"$workspaces/default/base"
in_workspace default commit -m base
in_workspace default bookmark create main -r @-
for name in agent other stacked; do
	in_workspace default workspace add --name "$name" "$workspaces/$name"
done
in_workspace agent new main
printf 'agent\n' >"$workspaces/agent/agent"
in_workspace agent commit -m 'agent work'
in_workspace agent bookmark create agentb -r @-
leftover=$(change_id agent @)
in_workspace agent new
in_workspace other new main
in_workspace other bookmark create otherb -r @
in_workspace stacked new agentb
other_wc=$(change_id other other@)
trunk=$(change_id agent main)

expect_workspace_failure 'is immutable' agent \
	abandon -r "$trunk:: & empty() & ~@ & description(exact:\"\")"
[[ $(change_id agent other@) == "$other_wc" ]]
[[ $(in_workspace agent bookmark list -T 'name ++ "\n"' otherb) == otherb ]]
expect_workspace_failure 'is immutable' agent describe -m taken other@
expect_workspace_failure 'is immutable' agent rebase -s "$trunk+" -o "$trunk"

in_workspace agent abandon "$leftover"
in_workspace agent describe -m 'agent work, described' agentb
printf 'fix\n' >>"$workspaces/agent/agent"
in_workspace agent squash --into agentb
in_workspace stacked workspace update-stale
[[ $(in_workspace stacked log --no-graph -r @- -T 'description.first_line()') == 'agent work, described' ]]

# Bookmarks have no mechanical guard; `jj op revert` restores one deleted from
# another workspace's stack, even after other workspaces ran operations.
in_workspace agent bookmark delete otherb
deletion=$(in_workspace agent op log --no-graph --limit 1 -T 'id.short()')
in_workspace default bookmark create unrelated -r main
in_workspace agent op revert "$deletion"
[[ $(in_workspace agent bookmark list -T 'name ++ "\n"' otherb) == otherb ]]

expect_workspace_failure '--ignore-immutable is blocked' agent --ignore-immutable describe -m taken other@
JJ_AGENT_ALLOW_IGNORE_IMMUTABLE=1 in_workspace agent --ignore-immutable describe -m taken other@
[[ $(in_workspace agent log --no-graph -r other@ -T 'description.first_line()') == taken ]]

# Agent jj pushes through the Nix git rather than whichever `git` is first on
# PATH; the push goes to a local bare remote, so no credential prompt can occur.
[[ $(run_agent jj -R "$jj_repo" config get git.executable-path) == "$real_git" ]]
push_remote="$workdir/push-remote.git"
"$real_git" init -q --bare "$push_remote"
push_repo="$workdir/push-repo"
run_agent jj --quiet git init "$push_repo"
run_agent jj --quiet -R "$push_repo" git remote add origin "$push_remote"
printf 'pushed\n' >"$push_repo/pushed"
run_agent jj --quiet -R "$push_repo" commit -m pushed
run_agent jj --quiet -R "$push_repo" bookmark create pushed -r @-
run_agent jj --quiet -R "$push_repo" bookmark track pushed --remote origin
run_agent jj --quiet -R "$push_repo" git push --remote origin --bookmark pushed
[[ $("$real_git" --git-dir "$push_remote" rev-parse pushed) == "$(run_agent jj -R "$push_repo" log --no-graph -r pushed -T 'commit_id')" ]]

# The git shim passes everything but a top-level `push` to the Nix git,
# including the option-only `--exec-path` query.
[[ $(run_agent git --version) == "$("$real_git" --version)" ]]
[[ $(run_agent git --exec-path) == "$("$real_git" --exec-path)" ]]

# A direct git push is blocked however the global options precede it; the
# remote keeps its ref after each attempt.
git_push_repo="$workdir/git-push-repo"
"$real_git" -C "$push_remote" branch -f git-pushed pushed
remote_before=$("$real_git" --git-dir "$push_remote" rev-parse git-pushed)
run_agent git init -q -b git-pushed "$git_push_repo"
run_agent git -C "$git_push_repo" config user.name 'Test User'
run_agent git -C "$git_push_repo" config user.email test@example.com
run_agent git -C "$git_push_repo" remote add origin "$push_remote"
printf 'git push\n' >"$git_push_repo/tracked"
run_agent git -C "$git_push_repo" add tracked
run_agent git -C "$git_push_repo" commit -q -m 'git push'
local_head=$(run_agent git -C "$git_push_repo" rev-parse HEAD)
# The backticks are literal text in the shim's message.
# shellcheck disable=SC2016
git_push_blocked='`git push` is blocked'
# shellcheck disable=SC2016 # The child shell expands its own positional argument.
expect_agent_failure "$git_push_blocked" bash -c 'cd "$1" && git push -f origin git-pushed' bash "$git_push_repo"
expect_agent_failure "$git_push_blocked" git -C "$git_push_repo" push -f origin git-pushed
expect_agent_failure "$git_push_blocked" git -c push.default=current -C "$git_push_repo" push -f origin git-pushed
expect_agent_failure "$git_push_blocked" git --git-dir="$git_push_repo/.git" push -f origin git-pushed
expect_agent_failure "$git_push_blocked" git --git-dir "$git_push_repo/.git" --no-pager push -f origin git-pushed
[[ $("$real_git" --git-dir "$push_remote" rev-parse git-pushed) == "$remote_before" ]]

# A message carrying a Co-authored-by trailer is refused before git or jj
# records it, whichever way the message arrives and whoever it names;
# ordinary messages, other trailers, and a "Generated with" line pass, and the
# override admits a requested co-author.
attribution_blocked='commit message carries a Co-authored-by trailer'
claude_trailer=$'subject\n\nbody\n\nCo-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>'
generated_line=$'subject\n\n\xf0\x9f\xa4\x96 Generated with [Claude Code](https://claude.com/claude-code)'
attribution_git_repo="$workdir/attribution-git-repo"
run_agent git init -q "$attribution_git_repo"
run_agent git -C "$attribution_git_repo" config user.name 'Test User'
run_agent git -C "$attribution_git_repo" config user.email test@example.com
printf 'tracked\n' >"$attribution_git_repo/tracked"
run_agent git -C "$attribution_git_repo" add tracked
run_agent git -C "$attribution_git_repo" commit -q -m initial
head_before=$(run_agent git -C "$attribution_git_repo" rev-parse HEAD)
printf 'attributed\n' >>"$attribution_git_repo/tracked"
expect_agent_failure "$attribution_blocked" git -C "$attribution_git_repo" commit -q -am "$claude_trailer"
expect_agent_failure "$attribution_blocked" git -C "$attribution_git_repo" commit -q -a --message="$claude_trailer"
expect_agent_failure "$attribution_blocked" git -C "$attribution_git_repo" commit -q -a -m subject -m 'Co-authored-by: Codex <codex@openai.com>'
printf '%s\n' "$claude_trailer" >"$workdir/attributed-message"
expect_agent_failure "$attribution_blocked" git -C "$attribution_git_repo" commit -q -a -F "$workdir/attributed-message"
# shellcheck disable=SC2016 # The child shell expands its own positional arguments.
expect_agent_failure "$attribution_blocked" bash -c 'printf "%s\n" "$2" | git -C "$1" commit -q -a -F -' bash "$attribution_git_repo" "$claude_trailer"
[[ $(run_agent git -C "$attribution_git_repo" rev-parse HEAD) == "$head_before" ]]
expect_agent_failure "$attribution_blocked" git -C "$attribution_git_repo" commit -q -a -m subject -m 'Co-authored-by: Ada Lovelace <ada@example.com>'
[[ $(run_agent git -C "$attribution_git_repo" rev-parse HEAD) == "$head_before" ]]
run_agent git -C "$attribution_git_repo" commit -q -a -m subject -m 'Signed-off-by: Test User <test@example.com>'
AGENT_ALLOW_CO_AUTHOR=1 run_agent git -C "$attribution_git_repo" commit -q --allow-empty -m subject -m 'Co-authored-by: Ada Lovelace <ada@example.com>'
[[ $(run_agent git -C "$attribution_git_repo" log -1 --format='%(trailers:key=Co-authored-by,valueonly)') == 'Ada Lovelace <ada@example.com>' ]]
# shellcheck disable=SC2016 # The child shell expands its own positional arguments.
run_agent bash -c 'printf "piped subject\n" | git -C "$1" commit -q --allow-empty -F -' bash "$attribution_git_repo"
[[ $(run_agent git -C "$attribution_git_repo" log -1 --format=%s) == 'piped subject' ]]
run_agent git -C "$attribution_git_repo" grep -q -F attributed

attribution_repo="$workdir/attribution-repo"
run_agent jj --quiet git init "$attribution_repo"
expect_agent_failure "$attribution_blocked" jj -R "$attribution_repo" describe -m "$claude_trailer"
expect_agent_failure "$attribution_blocked" jj -R "$attribution_repo" commit --message="$claude_trailer"
expect_agent_failure "$attribution_blocked" jj -R "$attribution_repo" new -m"$claude_trailer"
# shellcheck disable=SC2016 # The child shell expands its own positional arguments.
expect_agent_failure "$attribution_blocked" bash -c 'printf "%s\n" "$2" | jj -R "$1" describe --stdin' bash "$attribution_repo" "$claude_trailer"
[[ -z $(run_agent jj -R "$attribution_repo" log --no-graph -r @ -T description) ]]
# shellcheck disable=SC2016 # The child shell expands its own positional arguments.
run_agent bash -c 'printf "stdin subject\n\nbody\n" | jj --quiet -R "$1" describe --stdin' bash "$attribution_repo"
[[ $(run_agent jj -R "$attribution_repo" log --no-graph -r @ -T description) == $'stdin subject\n\nbody' ]]
run_agent jj --quiet -R "$attribution_repo" describe -m "$generated_line"
run_agent jj --quiet -R "$attribution_repo" log -r 'description(substring-i:"co-authored-by: claude")'

GIT_AGENT_ALLOW_PUSH=1 run_agent git -C "$git_push_repo" push -q -f "$push_remote" git-pushed
[[ $("$real_git" --git-dir "$push_remote" rev-parse git-pushed) == "$local_head" ]]

# Agent jj still publishes with the git shim first on PATH.
printf 'pushed again\n' >>"$push_repo/pushed"
run_agent jj --quiet -R "$push_repo" commit -m 'pushed again'
run_agent jj --quiet -R "$push_repo" bookmark set pushed -r @-
run_agent jj --quiet -R "$push_repo" git push --remote origin --bookmark pushed
[[ $("$real_git" --git-dir "$push_remote" rev-parse pushed) == "$(run_agent jj -R "$push_repo" log --no-graph -r pushed -T 'commit_id')" ]]
