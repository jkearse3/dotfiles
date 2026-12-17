# Rex

`rex skill show` prints Rex's command guide; read it before running anything.
Where it differs from the skill or these facts, they hold:

- Open each terminal in a new tab of your own session, with `rex run` or
  `rex window new`, never with `rex split` or `--split`, unless the user names
  another place.
- Open a job's or agent program's pane with `--keep-open`: without it, the pane
  can close when its program exits and take the exit code with it.
- Save the block ID of each pane you open. Close only those panes with
  `rex block close <block>`, since closing a tab can also end unrelated work.
- An empty `-b` selects your own pane, so write each block ID into the command
  itself, never through a shell variable.
- A terminal you open belongs to no Rex app, so when several apps are connected,
  a program in it cannot open a page or file there, through `rex open` or
  `$BROWSER`. Start each terminal with `--env REX_CLIENT=<client>`, naming the
  `owner` that `rex block inspect <your block> --json` reports for your own
  pane.
