# `jjx ensure`

`jjx ensure` makes an existing Git checkout usable with
[jj](https://jj-vcs.github.io/) by validating or creating a matching jj
workspace, then keeping jj's commit identity in agreement with Git's. It is
idempotent and deliberately conservative: a compatible workspace passes through
untouched, an incompatible one produces an error instead of being replaced, and
the only automatic repair is a narrowly authenticated fix for one relocation
scenario.

```console
$ jjx ensure [PATH] [--dry-run]
```

`PATH` defaults to the current directory and may be anywhere inside the
checkout. On success the command prints the canonical Git worktree root; on
failure it prints one concise `error:` line to stderr and exits nonzero.
`--dry-run` runs all discovery and pre-mutation safety checks, then describes
the single action execution would take without modifying anything.

## What it does

A path inside a jj workspace that has no `.git` is rejected before any action is
selected, because only colocated jj workspaces are supported (see
[Safety properties](#safety-properties)).

Each run selects exactly one action:

- **Nothing** — the checkout already has a compatible jj workspace, including a
  [shared workspace](#shared-workspaces) created by `jj workspace add`.
- **Initialize a primary checkout** — no `.jj` exists, so the repository is
  initialized with `jj git init --colocate`.
- **Initialize a linked worktree** — no `.jj` exists in a `git worktree add`
  checkout, so jj is initialized with `--git-repo` pointing at the worktree's
  private Git directory (see below).
- **Enroll a legacy linked workspace** — a compatible linked workspace that
  predates the identity marker gains one; its jj state is not reinitialized.
- **Repair a relocated linked workspace** — see
  [Relocation repair](#relocation-repair).

Except in shared workspaces, ensure compares Git’s resolved identity with
repository-local jj settings and writes only missing or changed values. Matching
user defaults do not replace repository settings. When the checkout and settings
are current, ensure needs no write access and `--dry-run` reports no changes.

After a **fresh initialization only**, the default branch's remote-tracking
bookmark is also tracked — see
[Tracking the default remote bookmark](#tracking-the-default-remote-bookmark).

## Linked worktrees

Git gives every linked worktree a private Git directory under the primary
repository's `.git/worktrees/<name>`. jj can use that private directory as its
Git backend, which gives each linked worktree an independent jj workspace (its
own working copy, operation log, and bookmarks) while all worktrees keep sharing
the primary repository's object database.

This is an **unsupported jj compatibility mechanism**, not a documented jj
feature, so `jjx ensure` refuses to treat path names as proof of identity.
Discovery requires the checkout to appear exactly once in `git worktree list`,
and for linked worktrees the private Git directory reached through the checkout
must be the same filesystem object as the one reached through that registration.
Retest `jjx ensure` after jj upgrades.

### The identity marker

When a linked workspace is initialized (or a compatible legacy one is enrolled),
`jjx ensure` writes a marker file, `jj-ensure-target`, into the worktree's
private Git directory. It records the authenticated attachment target — the
private Git directory itself, as raw filesystem bytes. The marker is created
exclusively (an existing marker is never overwritten) and advances only after a
successful relocation repair. Its purpose is to let a later run prove that a
stale jj target belongs to this workspace rather than to some unrelated
repository.

## Shared workspaces

Shared workspaces are always colocated: `jjx workspace add` passes `--colocate`,
and `jjx ensure` rejects a workspace without `.git`. `jj workspace add` in a
colocated repository creates a linked Git worktree whose jj workspace shares the
original workspace's jj repository: one operation log, one set of bookmarks, one
repository config. jj marks such a workspace by making `.jj/repo` a regular file
that points at the shared repository instead of a directory. The repository
keeps the Git backend of the workspace that owns it: the Git common directory
when that is the primary checkout, or the owning linked worktree's private Git
directory when `jj workspace add` ran in a linked workspace, rather than the new
worktree's private one.

Use one jj version for every command in a shared workspace. jj colocates
workspaces besides the default one only since 0.46.0; an older jj does not treat
the workspace as colocated, so it never updates the worktree's Git `HEAD`. After
an older jj moves `@`, the next command from jj 0.46.0 or later imports the
stale `HEAD` and rebuilds `@` on the old commit while keeping the working-copy
files, so `@` appears to revert everything in between. `jjx ensure` does not
detect a stale `HEAD`.

`jjx ensure` treats a `.jj/repo` file as a shared workspace and accepts it
unchanged once jj reports the checkout as its root and a backend whose Git
common directory is this checkout's. Anything else, such as a pointer to a
repository backed by a different Git repository, fails validation. A shared
workspace gets no identity marker, because relocation repair does not apply to
it, and no identity mirroring, because its repository-local jj config is the
shared repository's config, which `jjx ensure` mirrors whenever it runs in the
workspace that owns the repository.

## Relocation repair

Moving the primary repository breaks a linked workspace: jj's
`.jj/repo/store/git_target` file still holds the old absolute path to the
private Git directory. Recovery order matters:

1. Run `git worktree repair` so Git itself can identify the linked worktree's
   new private directory.
2. Run `jjx ensure` in the linked worktree.

`jjx ensure` rewrites `git_target` only when every check agrees: the workspace
is a linked worktree, the stale target no longer exists on disk, it exactly
matches the recorded identity marker, both old and new paths end in the same
`worktrees/<name>` pair sitting under a directory named `.git`, and the new path
sits under Git's currently discovered common directory. A target that still
exists points somewhere real but incompatible — that is not evidence of
relocation and is never rewritten.

The write is atomic (staged in the same directory, then `os.replace`d). After
rewriting, the repaired repository is re-validated against both jj and a fresh
Git discovery; only then does the identity marker advance. If validation fails,
the stale target is restored, and a rollback failure is reported alongside the
original error. Repair never touches Git's own registration, never recreates an
existing jj repository, and never modifies working-copy files — the operation
history survives.

## Commit identity mirroring

Git resolves the correct per-worktree identity through `includeIf gitdir:`
conditions, which key off the private Git directory. jj's config scoping keys
off the workspace checkout path instead, so a worktree checked out under an
unrelated directory would fall back to jj's default identity. To keep the two in
agreement wherever the checkout lives, `jjx ensure` reads Git's resolved
`user.name`, `user.email`, and SSH signing selection and writes them into the
workspace's `--repo` jj config:

- With `commit.gpgSign=true`, `gpg.format=ssh`, and a configured
  `user.signingKey`, jj gets `signing.backend = "ssh"`, the selected
  `signing.key`, and `revsets.git-sign-on-push = "~signed() & mine()"`.
- Otherwise jj gets `signing.backend = "none"` and
  `revsets.git-sign-on-push = "none()"`; non-SSH signing shapes are deliberately
  not guessed at.

If Git resolves no complete identity, nothing is mirrored. For a freshly
initialized workspace whose empty working-copy commit still carries jj's default
author, the author is realigned once via `jj metaedit --update-author`; a
pre-existing workspace's commits are never rewritten.

## Tracking the default remote bookmark

`jj git init` imports remote-tracking bookmarks but does not track them, so
after initializing over a checkout with a remote, the default branch shows up as
an untracked `name@origin` and pulls would not update a local bookmark until you
ran `jj bookmark track` by hand. After a **fresh initialization only**,
`jjx ensure` runs that command for you.

The default branch is taken from the remote `HEAD` that Git records locally in
`refs/remotes/<remote>/HEAD` — the same signal jj's own `trunk()` detection
uses, set by `git clone` and `git remote set-head`, read without any network
access. When exactly one remote has a recorded HEAD it is used; when several do,
`origin` wins. Anything else — no recorded remote HEAD, or a multi-remote tie
without an `origin` — tracks nothing rather than guessing.

Tracking is a convenience, never a gate. It runs only on fresh initialization,
so a bookmark you later `jj bookmark untrack` is not re-tracked on the next run.
A missing or ambiguous default is a silent no-op, and a detection or
`jj bookmark track` failure is reported as a `warning:` on stderr while the
ensure still succeeds — the validated workspace stays usable and you can track
manually.

## Safety properties

- Only colocated jj workspaces are supported. The jj workspace containing `PATH`
  (its nearest ancestor with a `.jj` directory) must have a `.git` at its root,
  unless `PATH` lies in a separate Git checkout nested below that workspace,
  which is then ensured on its own. Otherwise the command fails instead of
  resolving to an enclosing Git checkout, and `--dry-run` fails the same way.
  The error suggests removing a shared workspace with
  `jj workspace remove <name>` and recreating it with `jjx workspace add`, or
  converting a workspace that owns its repository with
  `jj git colocation enable`.
- Checkouts configured for Git LFS (via any active `.gitattributes`,
  `info/attributes`, configured, XDG, or system attribute file) are rejected
  before anything is touched, because jj does not support LFS.
- A pre-existing `.jj` that is not a plain directory, or a workspace whose jj
  root or Git backend does not match the checkout, fails validation instead of
  being replaced.
- A failed initialization removes only the `.jj` state that invocation created;
  a failed marker write removes only the marker so a later run can retry.
- Read-only jj queries run with `--ignore-working-copy`, so inspection never
  snapshots the working copy or creates jj operations.

## Package layout

- `src/jjx/commands/ensure.py` — the implementation; its module docstring is the
  authoritative behavioral summary.
- `tests/jj_ensure/test_jj_ensure.py` — behavior and safety tests against real
  `git` and `jj` binaries in temporary repositories.
- `src/jjx/cli.py` `completion_parser()` — the command tree the build turns into
  fish and zsh completions with `argparse-completions`; the scripts are
  generated, not checked in.
- `package.nix` — Nix build (`buildPythonApplication`); generates and installs
  the completions, wraps the binary so the tools it runs (`git`, `jj`, `fzf`,
  `codex-worktree`, `commit-message`, `direnv-worktree`, and `worktree-include`)
  are on `PATH`, and runs the test suites plus a `--help` smoke test as install
  checks.

## Development

Run the tests directly (`git`, `jj`, `fzf`, `fish`, `zsh`, `commit-message`, and
a `jjx` with its completion scripts must be on `PATH`; `PYTHONPATH` imports the
working tree and the `argparse_completions.testing` module the completion tests
drive the shells with):

```console
$ PYTHONPATH=src:../argparse-completions/src \
    python3 -B -m unittest discover -s tests -t . -p 'test_*.py'
```

The completion tests, `tests/jjx/test_completion.py`, complete with the scripts
installed beside the `jjx` on `PATH`, so they check the working tree only in the
build, where that `jjx` is the one just built. Build the package, which runs
every test as an install check:

```console
$ nix build .#jjx
```
