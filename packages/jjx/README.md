# jjx

`jjx` adds commands for [Jujutsu](https://jj-vcs.github.io/) workflows in these
dotfiles.

## Commands

| Command       | Purpose                                                      |
| ------------- | ------------------------------------------------------------ |
| `bookmark`    | Back up and land bookmarks.                                  |
| `description` | Format a revision description.                               |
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

## Explicit bookmark targets

Use `jj git push -b 'exact:"foo|bar"' --dry-run` to preview pushing only
`foo|bar`. The outer quotes protect the argument from the shell. The inner
quotes keep jj from treating `|` as a union. Inside them, escape a double quote
as `\"` and a backslash as `\\`.

Repeat `-b` for each bookmark. Never pass an empty selection to a bare push,
which can push the default set.

Use `jj rebase -b 'bookmarks(exact:"topic")' -d 'trunk()'` to move the branch of
`topic`. Repeat `-b` for more branches.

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
and prepare a colocated workspace. Use `worktrees path NAME` to locate it. Run
`worktrees path` to pick an added jj workspace across registered repositories
and print its path. The picker excludes main checkouts and Git-only worktrees.

Preview deletion with `worktrees remove NAME --dry-run`, then run
`worktrees remove NAME`. Use the registered label `REPO/NAME` from outside the
repository. Removal deletes ignored files and refuses unsaved work.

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
