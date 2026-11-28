# Rex

`rex skill show` prints Rex's command guide; read it before running anything.
Where it differs from the skill or these facts, they hold:

- Open a job's or agent program's pane with `--keep-open`: without it, the pane
  can close when its program exits and take the exit code with it.
- An empty `-b` selects your own pane, so write each block ID into the command
  itself, never through a shell variable.
