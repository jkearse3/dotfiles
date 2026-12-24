# codex-worktree

Codex records a disabled local skill by the absolute path of its `SKILL.md`. A
linked worktree has a different path. Run these commands from any checkout to
manage the current repository's overrides in `$CODEX_HOME/config.toml` (default
`~/.codex/config.toml`).

```sh
codex-worktree status         # preview both operations
codex-worktree sync           # preview changes to linked worktrees
codex-worktree sync --apply   # make linked worktrees match the main checkout
codex-worktree prune          # preview cleanup after removing worktrees
codex-worktree prune --apply  # remove confirmed stale copies
```

Sync replaces worktree-specific choices, including removing a path override when
the main checkout has none. It skips missing source skills. It copies settings
even when a new workspace starts empty, so they apply when its files appear.
Name selectors already apply across checkouts. Project config, trust,
permissions and credentials stay untouched. Restart Codex to pick up changes.

Only `[[skills.config]]` tables are edited, which is how Codex writes them. The
commands stop at an inline `config = [...]` list, and at a table for a path that
has anything but `path` and `enabled`.

Git's global `post-checkout` hook and `jjx workspace add` automatically sync
only the new worktree. Preparation errors produce a warning. To retry one
worktree, run `codex-worktree prepare WORKTREE`. Direct `jj workspace add` skips
the hook. Later changes propagate only when you run sync.

Prune uses JSON records under `$XDG_STATE_HOME/codex-worktree/` (default
`~/.local/state/codex-worktree/`), separate for each main checkout and Codex
config. It removes a recorded override only if the worktree has disappeared from
Git and disk and the path still has one rule with the copied value. Edited
values and reused directories are reported and kept. Losing this history leaves
sync usable but prevents pruning unrecorded overrides.
