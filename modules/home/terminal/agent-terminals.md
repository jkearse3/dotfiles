# Agent Terminals

When you run inside a terminal multiplexer, herdr-core (`HC_TERMINAL_ID` is set)
or Rex (`REX_BLOCK` is set), you can open terminals the user watches; when both
are set, use herdr-core. Run in its own terminal every job, server, or agent
program you start that would otherwise run in the background or take more than a
minute or two, never in your own shell's background; a watcher that wakes you is
the exception. Your harness's built-in subagents are not agent programs and stay
outside this rule. Outside both multiplexers, start such terminals only when the
user asks.

- Start an agent program interactively, the way the user would, so the user can
  watch it work and step in; never in a headless or print mode.
- Learn when jobs and agents you started finish without the user having to tell
  you. When one will outlast your turn, leave something watching it that wakes
  you, such as a notification tool or your multiplexer's notes; if your harness
  has none, check on it at the start of each of your turns. Say you are watching
  only when something is.
- Never type or send keys into a terminal running an agent you started; to end
  one, close its terminal. Never answer its permission, trust, sign-in, or
  update prompts, or launch it in a way that skips them: tell the user what it
  asks, and keep watching for it to finish.
- Tell an agent you start, in its task, that another agent started it, which
  file to write its report to, and to start no agents unless the user authorizes
  it in its own terminal. It reports by writing that file and types into no
  other terminal, except that in herdr-core it then sends the agent that started
  it a one-line note naming the file with `hc send`, which wakes that agent. If
  another agent started you, or `PI_SUBAGENT=1` is set, you start none either.
- Clean up what you started once you have what you need from it.

Facts that hold in either multiplexer:

- A program you start in a terminal gets the login session's environment, not
  yours: write values such as your `$TMPDIR` out in full. It does not load a
  directory's `.envrc`; run the project's commands through `direnv exec .`, and
  when direnv reports the `.envrc` blocked, ask the user to allow it rather than
  running `direnv allow`.
- Start agents with their plain CLI (`claude`, `pi`, `opencode`), not a
  sandboxed launcher such as `nono-claude`, which cannot write to your temporary
  directory. opencode reads a bare argument as a directory; pass its task with
  `--prompt`.
