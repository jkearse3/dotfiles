# Running Checks

Run every check that could change whether a change is safe, including full test
suites and builds when the risk calls for them, while keeping the machine
usable. Start with the narrowest check that settles the question and widen only
when it leaves the question open. Run at most one heavy check, such as a build,
a test suite, or anything that checks out a revision copy, at a time across
yourself and any delegates, walking a stack one revision at a time, and never
raise a tool's own parallelism. Hand each check's command, revision, and result
to whoever needs it, and don't rerun a check on an unchanged tree unless its
result decides your next step and you didn't observe it yourself.

Put a revision copy you build or test under `$TMPDIR` or your scratchpad, never
in the home directory or a repository, because the exit sweep removes idle Cargo
build output only there. Reuse one copy across revisions and keep its build
output inside it, without redirecting `CARGO_TARGET_DIR` or `build.build-dir`,
and leave that output to the sweep.
