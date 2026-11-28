# Rex Terminal

In Rex, the `rex` skill's guide gives the commands. Where it differs from the
Agent Terminals rule or these facts, they hold:

- Open a job's or agent program's pane with `--keep-open`: without it, the pane
  can close when its program exits and take the exit code with it.
- An empty `-b` selects your own pane, so write each block ID into the command
  itself, never through a shell variable.
