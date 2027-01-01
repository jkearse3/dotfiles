# worktrees

Run these examples from the main jj checkout. A bare name selects a workspace in
the current repository. Use `REPO/NAME` to address one from elsewhere.

| Task                                              | Interactive command           |
| ------------------------------------------------- | ----------------------------- |
| Stage a checkout without opening Rex              | `worktrees add login`         |
| Create and open in one step                       | `worktrees add login -o`      |
| Create with a session, without showing it         | `worktrees add login -b`      |
| Open or resume                                    | `worktrees open login`        |
| Create its session without showing it             | `worktrees open login -b`     |
| Rename, keeping the same folder                   | `worktrees rename login auth` |
| Move to a fresh change on trunk, keeping sessions | `worktrees reset auth`        |
| Close sessions and keep the checkout              | `worktrees close auth`        |
| Delete a closed checkout                          | `worktrees remove auth`       |
| Confirm, close sessions and delete                | `worktrees remove auth -c`    |

Use `worktrees add auth --path ../scratch --base @` to create a checkout named
`auth` in a sibling folder on the current change. Both arguments are relative to
the calling checkout. By default, `add` starts on `trunk()` and uses the folder
printed by `worktrees path --default NAME`. The repository is registered
automatically with either location.

Use the current name for removal. After `worktrees rename auth login`,
`worktrees remove login --dry-run` shows the original `../scratch` folder.
Removal requires a registered repository and deletes ignored files too. Bookmark
work you want to keep before removing the checkout.

Interactive `open` defaults to the calling app. Outside Rex, use
`worktrees open login --app rex`. With no target, `open` offers a picker. The
other commands on existing worktrees use the current worktree and fall back to
the picker.

## Checkout preparation

Default folders live under `~/.worktrees/<repository>/<name>`. The repository
part is the main checkout's path relative to home. Outside home, the path starts
with `_`, as in `~/.worktrees/_/srv/app/auth` for `/srv/app`. An existing
destination must be empty. A workspace keeps its folder after a rename, so
choose a different destination to reuse its old name.

`add` creates a colocated jj workspace and verifies its Git root. Before opening
Rex it runs `codex-worktree prepare`, `worktree-include` and
`direnv-worktree prepare` in order. This lets the new environment read the local
files copied from the main checkout. Each tool runs even if an earlier one
fails. A failed preparation leaves the checkout in place. Fix the cause, rerun
the listed commands and use `open` to start a session.

Warnings go to stderr. In particular, `codex-worktree prepare` treats a settings
sync error as a warning and returns success, so Rex can still open. A
preparation command that fails to start or exits unsuccessfully blocks opening.

## Find a path

`worktrees path auth` prints the existing checkout’s absolute path without
reading status or opening Rex. From another repository use
`worktrees path REPO/auth`. A missing name fails without printing a path. Bare
`worktrees path` opens the same picker as `open`, which can snapshot edits.
Cancellation prints nothing.

```sh
dir="$(worktrees path)" && test -n "$dir" && cd "$dir"
```

`worktrees path --default auth` predicts where `add auth` would put a checkout.
Omit `auth` to print the current repository’s default worktrees directory.
Neither prediction requires registration or creates anything. After
`worktrees rename login auth`, the actual path still ends in `login`, while the
predicted path ends in `auth`.

## Scripting

`worktrees list --current --json` returns an array for the registered repository
containing the caller. Omit `--current` to list all registered repositories.
Reading status can snapshot edits. A `free` jj state says nothing about
ownership. Check `unsaved` and `error`, `open` and `open_errors`, and
`processes` and `process_error` separately. Process inspection looks at working
directories and excludes the caller and its ancestors.

Add `--json` to any command in the table and give explicit names. Each parsed
request writes one object to stdout. Check the exit status and `ok`. On failure,
inspect `error`, `message`, `blockers` and `partial`. Check `effects` before
retrying. For example, if `add -o` or `add -b` creates a checkout and Rex fails,
use the returned `worktree` and `path` to resume. JSON `open` defaults to Rex
even outside it while Rex is the only supported app. Opening reports session IDs
and whether each was created and focused. With `-b`, `focused` is false. If
focus fails with an error, `focused` is null.

For `close`, `reset` and `remove`, preview the exact operation first.

```sh
worktrees remove login --close --dry-run --json
```

Inspect the path, sessions to close and any running programs. Removal deletes
ignored files too. Only a successful preview has `can_proceed: true` and a
`confirmation` token. After approval, supply that token to the same command.

```sh
worktrees remove login --close --confirm "$token" --json
```

A token identifies a plan. It cannot grant permission or reserve a checkout. A
changed checkout, different sessions to close or changed reset revisions require
a fresh preview. Removal rechecks safety after closing sessions. Surviving
processes or new edits can leave the checkout in place with `partial: true`. Run
from a separate session so the caller can receive the result.
