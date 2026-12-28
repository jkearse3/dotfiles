# Version Control

- Use jj, not Git, unless the user asks for Git. Before the first jj command in
  each checkout, run `jjx ensure`; if it fails, report the error and stop.
- Work on top of `@`, under a bookmark for the task.
- Finish verified work with `finalize-changes`, unless a skill does that step.
- Fold each fix into the task revision it fixes, even if pushed.
- Undo your jj operations with `jj op revert <id>`, never `jj op restore`, which
  also undoes other workspaces' work.
- A request to push the task's bookmark covers force-pushing it, but not
  rewriting trunk or overwriting commits someone else pushed.
