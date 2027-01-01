# jjx

`jjx` adds commands for [Jujutsu](https://jj-vcs.github.io/) workflows in these
dotfiles.

## Commands

| Command       | Purpose                                                      |
| ------------- | ------------------------------------------------------------ |
| `bookmark`    | Query, select, back up, push, rebase, and land bookmarks.    |
| `change`      | Interactively select a change.                               |
| `description` | Format a revision description.                               |
| `workspace`   | Remove a jj workspace.                                       |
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

Use [worktrees add NAME](../worktrees/README.md#checkout-preparation) to create
and prepare a colocated workspace. Use `worktrees path NAME` to locate it.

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

`go test` needs `jj`, `git` and `commit-message` on `PATH`.
