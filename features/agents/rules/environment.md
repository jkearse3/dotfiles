# Environment

- Shell commands run in non-interactive zsh on macOS, with GNU coreutils, sed,
  awk, grep, find, and xargs, but BSD tar.
- Search file contents with `rg`, not `grep`.
- Also installed: `fd`, `ast-grep`, and `yq` (mikefarah).
- `, <cmd>` runs a nixpkgs command that isn't installed; `nix-locate` finds the
  package that provides a file. Never search all of `/nix/store`.
- When `REX_BLOCK` is set, run background or long-running jobs through the
  `agent-terminals` skill, except watchers that wake you and built-in subagents.
- Run one heavy build or test at a time, counting agents you started.
- Run destructive checks and deliberately broken programs, with their setup and
  cleanup, only in a disposable sandbox or, offline, under
  `run-isolated -- COMMAND`. If you cannot, skip the check and say so.
