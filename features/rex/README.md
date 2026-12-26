# Known Rex behavior

The Environment rule, the `agent-terminals` skill, and the skill's Rex reference
rely on the Rex behavior below, observed with `rex 0.1.0-preview.21`. The pane
variables and default session, `--keep-open`, `rex wait`, and block targeting
and closing were rechecked with `rex 0.1.0-preview.25`. Some of it differs from
`rex --help`. Rex updates itself outside Nix, so after an update rerun the
reproductions and drop or correct each entry that no longer holds, along with
whatever relies on it. The last section lists the gaps that behavior leaves for
agents working in Rex.

The examples run in a Rex pane; `$b` is the block ID the previous command
printed.

## Shortcuts with unavailable actions

Rex 1.0.1 lists bindings in the order the client tries them. After loading
`init.lua`, check that every shortcut has its usual action first and
`discard_key` second, including in repeat mode.

```sh
rex keymap --json | jq -e '
  .bindings | group_by(.mode, .keys) |
  length > 0 and all(.[];
    length == 2 and .[0].action != "discard_key" and .[1].action == "discard_key")
'
```

To check the Mac client, switch between two tabs, then use `Ctrl+B {` to go back
and `Ctrl+B }` to go forward. With no forward history left, press `Ctrl+B }`
again at a fish prompt. The prompt should stay unchanged. Typing `}` on its own
should still insert the brace.

## `rex window new` names the tab and returns the full block ID

```console
$ rex window new demo -c "$PWD" --keep-open --focus=false --json -- sleep 30
{"window_id":"window:01a213bd-…","block_ids":["block:01a213bd-5a44-…"],…}
$ rex block inspect "$b" --json | jq -c '{session_id, block: .block | {label, window_id}}'
{"session_id":"session:01a1f160-…","block":{"label":"shell","window_id":"window:01a213bd-…"}}
$ rex window ls --json | jq -c '[.windows[].label]'
["Window 1a3b73a8","demo"]
```

The tab is labelled `demo`; the block keeps the label `shell`. `rex run` does
the reverse:

```console
$ rex run --label demo --keep-open --focus=false --json -- sleep 30
{"window_id":"window:01a213e3-…","block_ids":["block:01a213e3-85a3-…"],…}
$ rex block inspect "$b" --json | jq -c '.block.label'
"demo"
$ rex window ls --json | jq -c '[.windows[].label]'
["Window 1a3b73a8","Window 79ceaac2"]
```

`--label demo` labels the block and leaves the tab as `Window <suffix>`.

## A pane knows its block, and commands default to its session

Checked with `rex 0.1.0-preview.25`:

```console
$ rex window new env-probe --keep-open --focus=false --json -- bash -c 'env | grep "^REX_" | cut -d= -f1 | sort'
$ rex capture -b "$b" --trim
REX_BIN_DIR
REX_BLOCK
REX_SERVER
$ rex block inspect "$b" --json | jq -r '.block.session_id // .session_id'
session:01a1f160-…
$ rex whoami --json | jq -r .session_id
session:01a1f160-…
```

Rex sets no session variable. `$REX_BLOCK` holds the pane's full block ID, such
as `block:01a1f160-47ab-7f32-a7ea-ae7d241953e5`, and `rex window new` without
`-s` opens its tab in the session that holds that pane. `rex whoami --json`
reports the current `session_id` and `block_id`.

## Arguments reach the program unchanged

```console
$ rex window new quote --keep-open --focus=false --json -- printf '[%s]\n' 'Say `no earlier context` and $HOME "quoted" it'\''s
line2'
$ rex capture -b "$b" --trim
[Say `no earlier context` and $HOME "quoted" it's
line2]
```

Rex starts the command with the login shell's environment, not through a shell
that would expand it, so an agent's task text arrives byte for byte.

## Panes get the login environment

```console
$ rex window new env --keep-open --focus=false --json -- \
    bash -c 'echo "TMPDIR=$TMPDIR DIRENV=${DIRENV_DIR:-unset}"'
$ rex capture -b "$b" --trim
TMPDIR=/var/folders/39/…/T/ DIRENV=unset
```

An agent's own `$TMPDIR` (for example `/tmp/agent-501/ZdRQI47R/`) and its
project's direnv shell do not carry over.

## Without `--keep-open`, a pane takes its exit code with it

```console
$ rex run --focus=false --json -- bash -c 'sleep 2; exit 4'
$ sleep 4; rex wait "$b" --for 5s --json; echo "rc=$?"
Error: block or window target "block:01a213b6-a868-…" not found
rc=3
$ rex run --focus=false --json -- bash -c 'exit 5'
$ sleep 2; rex wait "$b" --for 5s --json; echo "rc=$?"
{"exit_code":5,"error":"exit status 5"}
rc=5
```

A program that runs past about a second closes its pane when it exits; a faster
failure stays open so its error can be read. `rex wait --help` says a block that
closes before the wait starts returns 1; here it returned 3.

## `rex wait --json` reports through its exit status and stdout

```console
$ rex window new job --keep-open --focus=false --json -- bash -c 'sleep 20; exit 2'
$ rex wait "$b" --for 2s --json; echo "rc=$?"
Error: wait timed out after 2s: context deadline exceeded
rc=1
$ rex wait "$b" --for 30s --json; echo "rc=$?"
{"exit_code":2,"error":"exit status 2"}
Error: exit status 2
rc=2
$ rex window new ok --keep-open --focus=false --json -- true
$ sleep 1; rex wait "$b" --for 5s --json; echo "rc=$?"
{"exit_code":0}
rc=0
```

It exits with the job's code and prints `{"exit_code":N}` to stdout, also when
the job ended before the wait started. A timeout prints nothing to stdout and
exits 1, which a job's own exit 1 also gives, so only the JSON tells them apart.

## Block commands find a full block ID without `-s`; an empty `-b` is your own pane

```console
$ rex capture -b "$b" --trim
$ rex wait "$b" --for 2s --json
$ rex send-key -b "$b" ctrl+c
$ rex block close "$b"
$ rex block call -b "$b" process; echo "rc=$?"
Error: block target "block:01a213ca-…" not found
rc=3
$ rex block call -b "" process | jq -r .child.name
login
```

`capture`, `wait`, `send-key`, `block call`, and `block close` all accept a full
block ID with no session. `-b ""` falls back to `$REX_BLOCK`, the caller's own
pane (its `login` process above), so an unset shell variable would send keys to
the agent itself.

## Scrollback and closing

`rex capture --help` gives about 64 MiB of scrollback, roughly 100,000 lines,
and `rex capture --trim` prints all of it:

```console
$ rex window new scroll --keep-open --focus=false --json -- seq 1 200000
$ sleep 3; rex capture -b "$b" --trim | wc -l
96400
$ rex capture -b "$b" --trim | head -1
103601
$ rex capture -b "$b" --trim | tail -1
200000
```

`--trim` printed the last 96,400 of the 200,000 lines without a gap, close to
the 100,000-line limit. `rex block close` ends the program still running in the
pane:

```console
$ rex window new demo --keep-open --focus=false --json -- sleep 30
$ rex block close "$b"; rex block call -b "$b" process; echo "rc=$?"
Error: block target "block:…" not found
rc=3
```

## `process` reports how the program ended

```console
$ rex window new sig --keep-open --focus=false --json -- sleep 300
$ kill -9 "$(rex block call -b "$b" process | jq -r .child.pid)"
$ rex block call -b "$b" process | jq -c '{child, last_exit}'
{"child":null,"last_exit":{"exit_code":-1,"error":"signal: killed"}}
$ rex window new int --keep-open --focus=false --json -- sleep 300
$ rex send-key -b "$b" ctrl+c; sleep 1; rex block call -b "$b" process | jq -c .last_exit
{"exit_code":-1,"error":"signal: interrupt"}
```

While the program runs, `child` names it and `last_exit` is null. A normal exit
gives `{"exit_code":N}`, with `error` when N is nonzero.

## Agents' status reports

Claude Code and opencode report their state with OSC 7501 escape sequences,
which `program_status` returns as `records`, each with `state`, `updated_at`,
and optionally `id`, `kind`, `msg`, and `app`; the root record, with no `id`,
comes first. Each agent below was started with
`rex window new … --keep-open --focus=false --json -- <agent> "<task>"` and its
status read once a second:

```console
$ prev=; for i in $(seq 1 60); do
>   s=$(rex block call -b "$b" program_status | jq -c '[.records[] | {id, state, kind}]')
>   [[ $s != "$prev" ]] && echo "t=$i $s"; prev=$s; sleep 1
> done
```

- Claude Code
  (`claude --name <stem> "Reply with the single word ok, then stop."`): `[]`,
  then `working`, then `done`. Its `done` record kept the same `updated_at` for
  minutes. Run with `--permission-mode default` and a task that runs a shell
  command, it reported `blocked` with `kind` `permission` and the command in
  `msg`. While it runs built-in subagents, each adds a record with an `id` after
  the root record. Its records were empty once it exited.
- opencode (`opencode --session ses_<stem> --prompt "<task>"`): `[]`, then
  `idle`, then `working` (a root record and one whose `id` is the session), then
  `idle` again at the turn's end, with no `done`. Its final `idle` kept the same
  `updated_at` for over a minute.

Because opencode reports `idle` both at startup and at a turn's end, a watcher
has to ignore the first `idle` it sees. A later `idle` marks a turn's end after
`working` or `blocked`, or when its `updated_at` is newer than the earlier
`idle`'s. A trivial opencode reply went from `working` to `idle` in about two
seconds, so a watcher checking every few seconds can miss `working` entirely.

## Known limitations

Agents working in Rex live with these gaps.

- **Rex cannot wake an agent.** Claude Code's Monitor tool turns the output of a
  command watching a helper into notifications, so a Claude parent ends its turn
  and still hears of the helper at once. An opencode parent learns of a finished
  helper only at its next turn.
- **opencode's turn end looks like its startup.** Claude Code reports `done` at
  a turn's end. OpenCode reports `idle`, which it also reports at startup and,
  per the Program Status Protocol, when interrupted. A helper's result file
  avoids reading the turn's end from status at all.
- **Status alone cannot count turns.** `done` followed by `done` reads the same
  as a re-sent report.
- **Sandboxed parents cannot use Rex.** A parent under a `nono` profile that
  does not grant the Rex socket cannot reach Rex.
- **Rex is a preview.** These entries hold for the versions named at the top and
  need rechecking after each Rex update.

A `rex do` Lua script that handles `terminal.program_status_changed` and
`terminal.child_exited` events could wake a parent when a helper's turn ends,
with nothing polling.
