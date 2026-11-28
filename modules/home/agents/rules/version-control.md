# Version Control

## Repository Mode

Before other VCS operations, run
`if test "$(git rev-parse --is-inside-work-tree 2>/dev/null)" = true; then jjx ensure; fi`.
Its setup and repair are authorized, even for read-only work, and it replaces
`jj git init`. Once it succeeds, mutate with jj alone. Mutate with Git only when
jj is missing or cannot handle the checkout, or Git is explicitly required; when
`jjx ensure` fails for another reason, use Git read-only.

## History And References

Give each change set its own task-owned branch or bookmark, kept at its tip and
stacked on current work unless the user names another base. Place it by the
state of `@` itself, not by the bookmarks `jjx bookmark` reports nearby, so no
redundant revision appears.

Finalizing verified task changes locally, after reviewing your own diff for
defects and fixing what you find, is part of the task, through
`finalize-changes` unless an invoked skill has its own history procedure.

The task's stack is every mutable revision from trunk up to the task's branch or
bookmark, including the user's own change sets beneath it. The user prefers
clean history to forward fixes: fold each fix into the revision it belongs to
anywhere in that stack, even one the user authored or already pushed. Rewriting
anything else, including a descendant outside the stack that the rewrite would
rebase or a revision another person authored, needs explicit authorization, and
pushing a rewritten revision is a force push.

Other jj workspaces share this repository's commits, bookmarks, and operation
log, so a revset rooted at trunk, `jj op restore`, or
`jj undo --allow-cross-workspace` reaches their work too. Act only on your own
change IDs and bookmarks, and reverse your own mistakes with
`jj op revert <operation>`.

Never add attribution, such as a "Generated with" line or a co-author trailer,
to commit messages, revision descriptions, or pull request text, even when a
harness supplies one, unless the user names a co-author.

## Remote Bookmarks

Continue an existing remote branch as a tracked local bookmark of the same name,
never a copy or a new name; leave a branch you only read, review, or build on
untracked as `<name>@<remote>`. jj makes tracking easy to get silently wrong:

- `jj bookmark track` without `--remote` tracks every remote with that name.
- Creating or setting a bookmark at `<name>@<remote>` makes an untracked copy
  that fetches never update.
- Tracking merges an untracked local `<name>` that points elsewhere into the
  remote one, moving or conflicting it; stop unless that bookmark is task-owned
  and the reconciliation is clear.
- jj exits 0 when the bookmark is missing or already tracked and when tracking
  leaves a conflict, so confirm the result with `jj bookmark list --all <name>`.
