# Environment

- Shell commands run in non-interactive zsh.
- Use `bash -c '…'` for Bash-specific syntax.
- The machine runs macOS.
- coreutils, sed, awk, grep, find, and xargs are GNU; tar is BSD.
- Never search all of `/nix/store`; find the package path first, e.g. with
  `nix-locate`.
- When `REX_BLOCK` is set, run background or long-running jobs through the
  `agent-terminals` skill, except watchers that wake you and built-in subagents.
- Never type into an agent you launched or skip its prompts; tell the user what
  it asks.
- Run one heavy build or test at a time, counting agents you started, at the
  tool's default parallelism.
- Build other revisions in one reused copy under `$TMPDIR` or scratch, keeping
  build output inside it.
- Confine destructive checks and deliberately broken programs to a disposable
  project sandbox or, offline, `run-isolated -- COMMAND [ARG...]`.
- Keep risky setup, redirections and cleanup inside it. Abort on setup failure,
  including a failed `cd`.
- Skip and report any risky check you cannot isolate.
