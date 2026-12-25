# jjx

`jjx` adds commands for [Jujutsu](https://jj-vcs.github.io/) workflows in these
dotfiles.

## Commands

| Command       | Purpose                                                      |
| ------------- | ------------------------------------------------------------ |
| `bookmark`    | Query, select, back up, push, rebase, and land bookmarks.    |
| `change`      | Interactively select a change.                               |
| `description` | Format a revision description.                               |
| `workspace`   | Create, locate, and remove prepared jj workspaces.           |
| `worktree`    | Interactively select a Git worktree.                         |
| `ensure`      | Initialize or validate jj state in an existing Git checkout. |
| `pull`        | Fetch, then rebase unpushed work onto what it sits on.       |

Explore the command tree and preview description formatting:

```console
$ jjx --help
$ jjx bookmark land --help
$ jjx description format --dry-run
```

Home Manager configures `jj x` as an alias for `jjx`, so commands also work as
`jj x bookmark land`.

## Pull

`jjx pull` fetches, then rebases the unpushed changes under `@` onto the newest
version of what they sit on, like `git pull --rebase`. Home Manager configures
`jj pull` as an alias for it.

- Changes on `trunk()` move onto the new `trunk()`.
- Changes on a pushed branch, such as a teammate's `feature@origin`, move onto
  that branch's new tip. A branch behind `trunk()` is not moved onto it; rebase
  it deliberately with `jj rebase`.
- Pushed commits are never rewritten.
- Changes that rewrite pushed commits, such as an amended commit of your own
  pull request, stay where they are.
- It stops and rebases nothing, naming the bookmarks so you can rebase by hand,
  when:
  - the branch no longer contains the changes' base and the base is not on
    `trunk()`, such as after a force-push, a squash-merge, or a deletion without
    merging;
  - several branches contain the base at different tips, such as stacked pull
    requests;
  - changes rewrite pushed commits whose branch has since changed on the remote.

It fetches from the remotes of `trunk()` and of the bookmarks the changes follow
or rewrite, such as `upstream` when `trunk()` is `main@upstream`, or from jj's
default remotes when there are none. It takes no arguments and acts on the
workspace in `JJ_WORKSPACE_ROOT` when set, as `jj util exec` sets it, else the
repository in the current directory.

## Checkout setup

Use `jjx ensure` directly when a checkout does not yet have jj state:

```console
$ jjx ensure /path/to/checkout
```

The path defaults to the current directory. See [ensure.md](ensure.md) for
checkout setup and linked-worktree safety.

## Workspaces

`jjx workspace add` takes the same arguments as `jj workspace add` and then
prepares the new workspace the way Git's `post-checkout` hook prepares a new
worktree, because `jj workspace add` never runs that hook:

```console
$ jjx workspace add --name feature
```

Given `--name` without a destination, as above, it creates the workspace at
`~/.worktrees/<repository>/<name>`, creating missing parent folders, so every
workspace lives in one place whichever tool made it. `<repository>` is the
primary checkout's path relative to the home directory, such as `dotfiles` for
`~/dotfiles`; a primary checkout outside the home directory uses `_/` followed
by its absolute path without the leading `/`, such as
`~/.worktrees/_/srv/app/feature`. The location is the same when the command runs
in one of the repository's other workspaces. If that folder exists and is not
empty, it fails before creating anything, naming the workspace that holds the
folder, such as one `jj workspace rename` renamed, which keeps its folder, or
saying that none of the repository's workspaces does; an existing empty folder
is used. A given destination is used as is, as `jj workspace add` uses it.

`jjx workspace path NAME` prints that location for `NAME` without creating
anything, and `jjx workspace path` prints the repository's
`~/.worktrees/<repository>` folder, so other tools find these workspaces by
asking jjx instead of repeating the rule.

It runs `codex-worktree prepare` to inherit Codex skill overrides for the new
workspace. A failure here produces a warning. Next, `worktree-include` copies
the local files selected by the primary checkout’s `.worktreeinclude`, and
`direnv-worktree prepare` authorizes the workspace’s `.envrc` when enabled. The
workspace root goes to stdout. If either of these last two steps fails, the
workspace is kept and the error names the commands to rerun.

`jjx workspace add` creates only colocated workspaces: it always passes
`--colocate` to `jj workspace add` and rejects `--no-colocate`. If the new
workspace still has no Git worktree of its own, it fails without preparing the
workspace, keeps it, and names the `jj workspace remove <name>` command that
removes it.

`jjx workspace remove [PATH]` removes the workspace containing `PATH` with
`jj workspace remove`, which snapshots its working copy into a commit and then
deletes its Git worktree and directory, including ignored files. It refuses
anything `jjx ensure` does not recognize as a workspace created by
`jj workspace add`, such as the primary checkout or a Git worktree with
independent jj state. `--dry-run` reports what would be removed.

## Development

`jjx` is a Go CLI; see "Go CLIs" in the repository's `AGENTS.md`. `main.go` runs
the command tree in `internal/command`, which calls one package for each thing
that jjx works on, such as `internal/bookmark`. Its tests use real repositories,
and the build runs them too:

```console
$ go test ./packages/jjx/...
$ nix build .#jjx
```

`go test` needs `jj`, `git`, `fzf`, and the programs that prepare a workspace or
format a description on `PATH`, such as those that Home Manager installs.
