---
name: diff-review-eval
description: >-
  Evaluates changes to the diff-review skill by running versions of its reviewer
  on fixed cases with known bugs through `nix run .#diff-review-eval`, then
  scoring them with blind judges and recording the totals in
  `packages/diff-review-eval/results.md`. Use when the user asks to evaluate,
  benchmark, or test a change to diff-review, or to compare versions of it. Not
  for reviewing code (use diff-review) or evaluating other skills.
---

# diff-review Eval

Compare versions of `diff-review`'s reviewer on the same cases and record which
catches more known bugs with less noise. The `diff-review-eval` command prepares
runs and scores them; this session dispatches every reviewer and judge as a
fresh subagent. `packages/diff-review-eval/README.md` defines the terms, the
cases, the brief rules, and every number `score` prints.

## Plan The Run

1. **Choose the tier and get the go-ahead.** Recommend `quick` for one change,
   and `full` before landing a change to the finding bar or the reviewer's
   process, or when quick totals differ by two known bugs or fewer. Give the
   user the README's cost estimate for the tier and variant count, and start no
   run, including a rerun or a follow-up run, until the user approves it. To
   test a change aimed at particular known bugs, name their cases with `--case`
   and give each version several variants, each copy with one added file so its
   contents differ, so the counts show whether a hit repeats; a targeted run
   does not replace the tier run before landing.
2. **Make one variant per version, changing one idea per variant**, so a
   difference has one cause. For the unedited skill, extract the copy at the
   revision just below the change being evaluated into `$TMPDIR`:

   ```sh
   commit="$(jj log --no-graph -r <revision> -T commit_id)"
   mkdir -p "$TMPDIR/diff-review-before"
   git archive "$commit" modules/home/agents/skills/diff-review \
     | tar -x -C "$TMPDIR/diff-review-before"
   ```

   and pass `$TMPDIR/diff-review-before/modules/home/agents/skills/diff-review`.
   Edits to `SKILL.md` are not measured; test those by hand.

3. **Place the run.** Put the run directory in the session scratchpad or
   `$TMPDIR`, never inside a working copy. When the harness limits subagents'
   reads to the working directory and scratchpad, pass `--cache` there too, so
   reviewers can read the PR worktrees.

## Run It

1. Run
   `nix run .#diff-review-eval -- init <run-dir> --tier <tier> --variant <name>=<skill-dir> ...`.
2. Dispatch one fresh subagent per brief in `<run-dir>/run.json`, no more than 8
   at once, each told only to read and follow its brief file. Redispatch once
   any brief whose result is missing or has no Coverage section; after a second
   failure, write `FAILED` as the first line of its result.
3. Run `nix run .#diff-review-eval -- judge <run-dir>`, then dispatch one fresh
   subagent per brief in `<run-dir>/judging/judges.json`, no more than 8 at
   once.
4. Run `nix run .#diff-review-eval -- score <run-dir>`. When it reports a
   malformed judgment, redispatch that judge once with the error.

## Read The Totals

Read totals, not single cases: one run moves a case by one or two known bugs, so
a difference in totals of two or fewer is noise until a second run repeats it.
Weigh recall (known bugs found, especially High or Critical) against noise
(wrong and misstated findings, bait raised). Name any warnings: a review that
changed its repository or failed is not evidence.

## Record

Record the run in `packages/diff-review-eval/results.md`:

- Replace the Baseline only when a skill change lands with a full-tier run the
  user approved; otherwise leave it as it is.
- A Baseline records the date, the reviewer and judge models, and the `score`
  output, with any temporary source path in it replaced by the revision the
  variant came from, and a package revision that will not be published replaced
  by the revision it became.
- When a measured idea is not kept, add it to Tried and dropped: what it aimed
  at and the evidence against it, in a few lines.

Then finalize the record with `finalize-changes`, in the revision whose change
it measures. Keep the run's `run.json`, `changed.json`, `briefs/`, `results/`,
`judging/`, and `judgments/` in a new directory from
`agent-store new --workspace <workspace-root> --dir diff-review-eval <slug>`,
since they explain each miss when choosing the next change, then delete the run
directory; the PR cache may stay.

## Report

Lead with the verdict per variant against the baseline and whether the
difference clears the noise threshold, then the totals table, the warnings, the
`results.md` revision, and anything skipped.
