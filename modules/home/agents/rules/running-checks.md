# Running Checks

Run every check that could change whether a change is safe, including full test
suites and builds when the risk calls for them, but keep the machine usable:
start with the narrowest check that settles the question, run at most one heavy
check (a build, a test suite, or anything that checks out a revision copy) at a
time across yourself and your delegates, walk a stack one revision at a time,
and never raise a tool's own parallelism. Hand each check's command, revision,
and result to whoever needs it, and don't rerun it on an unchanged tree unless
it decides your next step and you didn't observe it yourself.

Put a revision copy you build or test under `$TMPDIR` or your scratchpad, where
the exit sweep removes idle Cargo build output. Reuse one copy across revisions
and keep its build output inside it, without redirecting `CARGO_TARGET_DIR` or
`build.build-dir`.
