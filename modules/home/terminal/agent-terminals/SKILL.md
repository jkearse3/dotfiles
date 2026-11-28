---
name: agent-terminals
description: >-
  Runs jobs, servers, and helper agent programs in herdr-core or Rex terminals
  the user can watch: launching them interactively, learning when they finish,
  collecting an agent's report from a file, and cleaning up. Use before starting
  any job, server, or agent program in a herdr-core or Rex terminal, as the
  Agent Terminals rule requires. Not for the harness's built-in subagents, or
  for arranging the Herdr app's window (use herdr-app).
---

# Agent Terminals

Run what you start where the user can watch it, and see it through to a result
without the user having to tell you when it finishes. The Agent Terminals rule
says when and sets the limits; this skill says how.

## Multiplexer

Use herdr-core when `HC_TERMINAL_ID` is set, even if `REX_BLOCK` is also set;
otherwise use Rex. Read its reference now, `references/herdr-core.md` or
`references/rex.md`: each names the tool's own command guide and the facts that
override it.

## Conventions

- Start an agent program interactively, the way the user would, so the user can
  watch it work and step in; never in a headless or print mode.
- Tell an agent you start, in its task, that another agent started it and which
  file to write its report to. It reports by writing that file and types into no
  other terminal, except as the multiplexer's reference allows.
- When something you started will outlast your turn, leave something watching it
  that wakes you, such as a notification tool or your multiplexer's notes; if
  your harness has none, check on it at the start of each of your turns. Say you
  are watching only when something is.
- End an agent by closing its terminal, and clean up everything you started once
  you have what you need from it.

## Facts

- A program you start in a terminal gets the login session's environment, not
  yours: write values such as your `$TMPDIR` out in full. It does not load a
  directory's `.envrc`; run the project's commands through `direnv exec .`, and
  when direnv reports the `.envrc` blocked, ask the user to allow it rather than
  running `direnv allow`.
- Start agents with their plain CLI (`claude`, `pi`, `opencode`), not a
  sandboxed launcher such as `nono-claude`, which cannot write to your temporary
  directory. opencode reads a bare argument as a directory; pass its task with
  `--prompt`.
