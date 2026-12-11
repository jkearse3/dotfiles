# Version Control

- In a Git repo, run `jjx ensure` before anything else; if it fails, change
  nothing.
- Use jj, not Git, unless the user asks for Git.
- Work on top of `@` unless told otherwise.
- Create a bookmark for the task's work.
- Finish verified work with `finalize-changes`, unless a skill does that step.
- Fold each fix into the revision it fixes, anywhere from trunk to the task
  bookmark, even if pushed.
- Name revisions by change ID, not broad revsets like `trunk()..`; other
  workspaces share this repo.
- Undo your jj operations with `jj op revert <id>`, never `jj op restore`.
- To continue a remote branch, run `jj bookmark track <name> --remote <remote>`,
  then check it with `jj bookmark list --all <name>`.
- Force pushes, including pushes of rewritten revisions, need their own
  approval.
- Never credit an agent in commits or PRs.
