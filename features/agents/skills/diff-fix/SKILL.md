---
name: diff-fix
description: >-
  Reviews a finalized local jj revision, range, stack, or bookmark with
  diff-review, fixes blockers and checks minor corrections locally, reshaping
  task-owned revisions when needed. Use when the user asks to fix, converge, or
  review-and-fix a finalized diff target in a jj repository. Not for working
  changes, Git-only checkouts, one-off bug fixes, read-only review, remote-only
  targets, or publication.
---

# Diff Fix

Get a fresh reviewer for the finalized jj target and each follow-up. This
session fixes or delegates, checks the edits and decides what the user left
open. Only minor corrections after a pass can finish with local checks. If a
required review cannot run independently, stop and report.

Reviews share check evidence, the user's decisions, the decisions this session
takes, and every review's confirmed findings. Pass findings on without matching
them. Each review judges which still hold or keep recurring. Never lower the
finding bar, edit criteria except as the Decisions section amends them, or
phrase requests to suppress findings.

## Target

Resolve the target as `diff-review` does, and require a jj repository, no
`<target> & immutable()` revisions, and an empty `@` above the target. Before
each review and at the end, `@` is an empty child of the target's tip. Refer to
revisions by change ID, since every squash rewrites commits.

- Take criteria, context, user decisions, earlier decisions, check evidence,
  supplied findings, declined candidates, and any reservation of decisions for
  the user from the request.
- Squash fixes into target revisions and rebase descendants within the task's
  stack. Never expand the rewrite boundary without user approval. Never push.
- For a confirmed finding, this session may reshape local, task-owned revisions
  within the target by splitting, reordering, or moving changes between them.
  Respect user decisions, including approved placements. When the user reserves
  decisions, set aside any reshape they have not approved.

## Decisions

This session decides, instead of asking the user, each `design` or `question`
finding no decision settles, each fixer's `needs-decision` return, and whether
to accept each fixer's `rejected` return. It takes the option the evidence best
supports that stays within the criteria and binding decisions, as the next
paragraph defines them; when no option does, it sets the finding aside for the
Report. It records each decision with the finding, the option taken, the options
rejected, the evidence, the revisions its fix touched, and its kind: `taste`
when the evidence favors no option and the choice is preference, such as naming,
wording, or which of two sound designs to keep, and `evidence` otherwise. When
the request reserves decisions for the user, set each of these aside for the
Report instead of deciding it, and set aside again each one a later review still
raises.

- Only the user's decisions bind a finding.
- Replace an earlier agent choice when a confirmed finding shows it was wrong on
  evidence the choice overlooked. Set the finding aside for the user if a
  handover would not cover the replacement.
- Record the replaced choice and each criterion it changes. Give every later
  reviewer and fixer the amended criteria in place of the originals, each marked
  with the decision that changed it.

## Loop

- When the request supplies findings, begin at step 2 with them as confirmed
  findings. Include them as earlier findings in the first review.
- Only step 1 counts as a review. Run it at least once before finishing.

1. **Review.** Resolve the target from its base to its current tip and follow
   `diff-review` with the request's granularity. Review the whole target on the
   first review and after a reshape. Otherwise follow up from the commits
   recorded before fixing. Dispatch the reviewer in this session to keep the
   review independent. Never hand the whole review to one subagent. Give the
   review the criteria, the context, the check evidence, every user decision and
   every decision this session took so far, every earlier review's confirmed
   findings as its earlier findings, the request's declined candidates, and a
   request to cover the repository's checks at the tip. Include results from
   earlier reviews and fixes, keeping the command, commit and relevant
   conditions. Preserve explicit rerun requests. `blocked` stops the run.
2. **Choose fixes.** Set aside for the Report anything outside the authority in
   Target, checking all affected revisions and descendants, even those only
   rebased. Decide each unsettled `design` or `question` under Decisions.
   Include the reviewer's minor corrections within scope alongside the fixes.
   Treat supplied findings as findings even when they concern wording.
   - When nothing remains to fix, go to Review if none ran. Otherwise finish,
     reporting unmet or undecided criteria and coverage gaps.
   - Before fixing after every fifth review, or as often as the request sets,
     ask whether to continue, giving each review's confirmed finding count.
     Count corrections separately.
3. **Fix.** Before fixing, record the current operation ID
   (`jj op log -n1 --no-graph -T 'id.short()'`) and the change and commit IDs of
   each revision in `descendants(<target's first revision>)` and of that
   revision's parents.

   - If only history needs changing, go to Reshape.
   - Fix and check content and descriptions first, including minor corrections.
     Work here or use one fresh fixer when the fixes would crowd this session's
     context.

   Give a dispatched fixer the target's change IDs, the findings and corrections
   with their owners, criteria, context and decisions. The fixer follows
   `coding-style`, performs no delegation, and fixes each finding's root cause
   on every path its owner holds, searching for those paths itself rather than
   relying on the finding's path set and checking a correction's wording against
   the code before using it; the next review raises paths that later revisions
   hold. It visits owners earliest first: `jj new <owner>`, edit, then
   `jj squash --into <owner>`. When a squash leaves a target revision
   conflicted, it resolves the conflict the same way in that revision, keeping
   the revision's intent. When a fix makes its owner's description inaccurate or
   a finding or correction concerns it, it composes a replacement from the
   description, the facts, and the fix's diff as `finalize-changes`' Runbook
   step 3 does, formats it with `commit-message format`, validates that exact
   value with `commit-message validate --require-body` and the options
   `references/revision-descriptions.md` sets, and sets it with
   `jj describe <owner> --message "$desc"`. It runs no other VCS mutation,
   touches no revision outside the target, and ends with `jj new <tip>`. Per
   item it returns `fixed` only after checks pass at the owner (give the
   revision, commands, tested commits, results and relevant conditions),
   `rejected` with evidence, or `needs-decision` with the question. It names any
   unresolved conflict. Decide each `needs-decision` and `rejected` return for
   later rounds.

4. **Check** what the fixer changed against the recorded commits. No revision
   but `@` may have joined or left `descendants(<target's first revision>)`,
   that revision's parents must keep their commits, `@` must be an empty child
   of the tip, and
   `jj log -r 'descendants(<target's first revision>) & conflicts()'` must list
   nothing. For each target revision whose commit changed,
   `jj interdiff --from <recorded commit> --to <change ID>` must hold only the
   fixes and conflict resolutions the fixer reported, and for each other changed
   revision except `@` it must be empty. Every check the fixer reports for a
   `fixed` item must have a passing result. Compare each rewritten description
   with its original. Require a reported reason and the same validation as in
   Fix for each change. On failure follow Failed checks.
   - Keep fixes with the revisions that introduced the defects. For in-scope
     defects present at the base, apply Sequencing in `finalize-changes`.
   - Reassess pending reshapes after checking the fixes. If a reshape is needed
     and authorized, go to Reshape.
5. **Finish locally** only when the last review passed and this round fixed only
   minor corrections from that review. Otherwise return to Review.
   - Compare the edits with the reviewer's exact replacements and the owning
     diffs. Confirm every correction taken on is accurate and still meets Minor
     corrections in `diff-review`'s `references/findings.md`. Return to Review
     for any other edit, unresolved fix or uncertainty.
   - Compare every affected tree with its recorded commit. Expect no file
     changes for descriptions and only the reviewed comment edits otherwise.
   - Cover all affected checks at each owner and descendant, including the tip,
     following Evidence and Checks in `diff-review`'s `references/reviewer.md`.
     Follow Failed checks on a tree mismatch or missing or failed check.

## Reshape

- Record the base, tip and descendant commits immediately before reshaping. Use
  them for the comparisons below.
- Follow `finalize-changes` on the affected range only. Keep the task bookmark
  at the full target's tip if it marked the old tip. Otherwise skip the bookmark
  step.
- Verify that only the intended changes moved. Preserve the full target's base
  commits and final tree. Require empty interdiffs for rebased descendants
  outside the target.
- Verify each resulting revision independently, including its description. Leave
  the stack conflict-free with an empty `@` directly above the tip.
- On failure after mutation, follow Failed checks. Otherwise return to Review
  with the resulting target's change IDs.

## Failed checks

- Stop as `stopped` and report this round's operations after the recorded one
  that `jj op log` lists with this run's commands.
- Give `jj op revert <operation>` newest first. Never offer `jj op restore`,
  which also undoes other workspaces' operations.

## Report

Lead with the outcome (`finished`, `blocked`, `stopped` with reason, or
`stopped by user`), independent review count and anything preventing delivery.
Omit empty sections.

- **Review:** last reviewed tip and status, unresolved or set-aside findings
  with reasons, unmet or undecided criteria and coverage gaps.
- **Corrections:** what was checked locally after that review, how, and any
  corrections left open. Attribute the review only to the commits it covered.
- **Decisions:** each decision as recorded, `taste` before `evidence`.
- **Revisions:** changes created, rewritten or removed, descendants rebased,
  final tip and where `@` ends.
- Offer to revisit decisions or address outstanding findings and criteria.
