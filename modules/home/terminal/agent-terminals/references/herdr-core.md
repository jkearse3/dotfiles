# herdr-core

`hc --skill` prints herdr-core's command guide; read it before running anything.
Where it differs from the skill or these facts, they hold; for example, never
`hc send` or `hc keys` to an agent you started.

- An agent you start sends you a one-line note naming its report file with
  `hc send` after writing it, which wakes you; tell it to in its task.
- `hc run` types a note into your input when a terminal exits, blocks, or
  errors, but not when an agent finishes a turn; `--no-notify` stops these
  notes.
- `--rm` removes a terminal that ends before you wait on it, along with its exit
  code.
- `hc wait` exits 0 whatever happened, so read its JSON, and pass a `--timeout`
  below your shell tool's limit. `hc wait --children any` misses a turn that
  ends while no wait runs, so check each agent with `hc get` too. An agent
  started with its task as an argument can report `idle` before it starts; while
  its `turn` is 0, it has not finished.
- A terminal keeps about 1,100 lines. For more, run
  `bash -c 'set -o pipefail; <command> 2>&1 | tee <log>'` with an absolute
  `<log>`, which keeps the job's exit code.
