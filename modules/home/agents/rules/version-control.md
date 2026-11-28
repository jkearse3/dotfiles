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
redundant revision appears. Finalized jj work leaves `@` an empty child of the
tip.

Finalizing verified task changes locally, after reviewing your own diff for
defects and fixing what you find, is part of the task, through
`finalize-changes` unless an invoked skill has its own history procedure;
publishing is not.

The task's stack is every mutable revision from trunk up to the task's branch or
bookmark, including the user's own change sets beneath it. The user prefers
clean history to forward fixes: fold each fix into the revision it belongs to
anywhere in that stack, even one the user authored or already pushed. Rewriting
anything else needs explicit authorization: a revision outside the stack,
including a descendant the rewrite would rebase, or one another person authored
or of uncertain ownership. Pushing a rewritten revision is a force push.

Every finalized revision is one coherent concern and is safe to land on main by
itself: if history stops there, the codebase builds, passes its checks, keeps
required behavior, and is safe to deploy, with no reliance on a later revision.
Reach that by ordering rather than new mechanisms: land internals before what
exposes them, and add a replacement safeguard before removing the original. Keep
interfaces usable by consumers the revision cannot update, and keep persisted
state from the parent revision usable or migrate it in the same revision, unless
the user requested or approved the break and the description declares it; when
compatibility costs more than it is worth, propose the break with that cost
first. Supporting tests, documentation, configuration, and migrations belong in
the earliest revision that needs them. Keeping a known-failing revision needs
the user's approval.

Never add attribution, such as a `Co-authored-by` trailer or a "Generated with"
line, to commit messages, revision descriptions, or pull request text, even when
a harness supplies one, unless the user names a co-author.

## Shared jj Workspaces

When `.jj/repo` is a file, the checkout is one of several workspaces sharing a
repository, operation log, and bookmarks. Another workspace's working-copy
commit (`<name>@`) and its ancestors outside trunk and the task's stack belong
to that workspace. Without explicit authorization, don't rewrite, abandon, or
move bookmarks on them, and don't run repository-wide operations such as
`jj op restore`, `--allow-cross-workspace`, or `--ignore-immutable`. A revset
rooted at trunk reaches those commits, so target your own change IDs and
bookmarks instead; when jj refuses because a commit is immutable, narrow the
target. `jj undo` refuses after other workspaces' operations, so reverse a
mistake with `jj op revert <operation>`. Update a stale working copy only when
your own stack's rewrite made it stale; otherwise stop and report.

## Remote Bookmarks

Continue an existing remote branch as a tracked local bookmark of the same name,
never a copy or a new name; leave a branch you only read, review, or build on
untracked as `<name>@<remote>`. Tracking someone else's branch does not
authorize pushing to it. jj makes tracking easy to get silently wrong:

- `jj bookmark track` without `--remote` tracks every remote with that name.
- Creating or setting a bookmark at `<name>@<remote>` makes an untracked copy
  that fetches never update.
- Tracking merges an untracked local `<name>` that points elsewhere into the
  remote one, moving or conflicting it; stop unless that bookmark is task-owned
  and the reconciliation is clear.
- jj exits 0 when the bookmark is missing or already tracked and when tracking
  leaves a conflict, so confirm the result with `jj bookmark list --all <name>`.
- `jj git push --bookmark` tracks the remote bookmark it creates, so a new
  bookmark needs no tracking before its first push.
- Quote names with special characters as `"<name>"` and `"<name>"@<remote>`.

## Publication

Push, publish references, or create, merge, or close pull requests and other
remote artifacts only when explicitly asked, after inspecting exactly what goes
where and the remote state. Publish dependent stacks parent-first unless the
host's workflow is atomic. Force-pushing requires explicit approval.
