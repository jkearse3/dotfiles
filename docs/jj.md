# Jujutsu workflows

Run [jj-ensure](../packages/jj-ensure/README.md) in an existing Git checkout to
set up jj. It also works before the first Home Manager activation through the
[development shell](installation.md).

| Task                                                         | Command          | Direct executable | Shell shortcut |
| ------------------------------------------------------------ | ---------------- | ----------------- | -------------- |
| [Follow the upstream](../packages/jj-pull/README.md)         | `jj pull`        | `jj-pull`         |                |
| [Land a local stack](../packages/jj-land/README.md)          | `jj land`        | `jj-land`         | `jjbl`         |
| [Back up a remote bookmark](../packages/jj-backup/README.md) | `jj backup NAME` | `jj-backup`       | `jjbb`         |

Home Manager registers these jj aliases explicitly. Use `jj -R PATH` before the
command to target another checkout. Other global jj options do not pass through
to the helpers. Use the direct executables for Fish and Zsh completion.

Use `jj log` and `jj bookmark list` to inspect revisions and bookmarks. In
Neovim, `<leader>jl` and `<leader>jb` open the stack and bookmark pickers.

Use `commit-message format` and `commit-message validate` on text before running
`jj describe`.

## Explicit bookmark targets

Use `jj git push -b 'exact:"foo|bar"' --dry-run` to preview pushing only
`foo|bar`. The outer quotes protect the argument from the shell. The inner
quotes keep jj from treating `|` as a union. Inside them, escape a double quote
as `\"` and a backslash as `\\`.

Repeat `-b` for each bookmark. Never pass an empty selection to a bare push,
which can push the default set.

Use `jj rebase -b 'bookmarks(exact:"topic")' -d 'trunk()'` to move the branch of
`topic`. Repeat `-b` for more branches.

## Workspaces

Use [worktrees add NAME](../packages/worktrees/README.md#checkout-preparation)
to create and prepare a colocated workspace. Use `worktrees path NAME` to locate
it. Run `worktrees path` to pick an added jj workspace across registered
repositories and print its path. The picker excludes main checkouts and Git-only
worktrees.

Preview deletion with `worktrees remove NAME --dry-run`, then run
`worktrees remove NAME`. Use the registered label `REPO/NAME` from outside the
repository. Removal deletes ignored files and refuses unsaved work.
