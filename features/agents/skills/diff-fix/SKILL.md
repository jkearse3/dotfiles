---
name: diff-fix
description: >-
  Repeatedly reviews a finalized local jj revision, range, stack, or bookmark
  with diff-review and fixes findings, including by splitting, reordering, or
  moving changes between task-owned revisions. Use when the user asks to fix,
  converge, or review-and-fix a finalized diff target in a jj repository. Not
  for working changes, Git-only checkouts, one-off bug fixes, read-only review,
  remote-only targets, or publication.
---

# Diff Fix

Review a finalized jj target, fix what the review confirms, and review again
until a review confirms nothing left to fix. This session runs the loop, fixes
each round's findings or hands them to a fresh fixer, checks each fix's diff,
and decides what the user's decisions leave open. It never reviews the target,
since the review must stay independent of whoever fixes; if the host cannot
start a fresh reviewer, stop and report.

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

Only the user's decisions bind a finding. A decision this session took earlier
gives way when a confirmed finding's evidence, which that decision did not
weigh, shows it is a mistake: decide the finding on that evidence, record the
decision it replaces and each criterion it amends, and give every later review
and fixer, in place of each criterion that states the replaced decision, that
criterion amended to match, marked with the decision that amended it. When a
handover would not cover the replacement, set the finding aside for the user
instead.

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
2. **Finish** when no confirmed finding is left to fix. Set aside for the Report
   any finding with no valid fix within the authority in Target. Check every
   affected revision and descendant, including any that would only be rebased.
   Then decide each `design` or `question` finding no decision settles. Criteria
   `not satisfied`, areas a review leaves uncovered, and criteria it cannot
   decide, `blocked` or checkable only by a person, never block finishing and go
   to the Report. Otherwise, after every fifth review, or as often as the
   request sets, ask the user whether to continue before fixing, giving each
   review's number of confirmed findings.
3. **Fix.** Choose whether this round reshapes history or fixes content and
   descriptions. Carry remaining findings into the next review. Record the
   current operation ID (`jj op log -n1 --no-graph -T 'id.short()'`) and the
   change and commit IDs of each revision in
   `descendants(<target's first revision>)` and of that revision's parents
   before fixing.

   - For a reshape, follow Reshape instead of the fixer and its checks.
   - Otherwise fix the findings here or use one fresh fixer when they would
     crowd this session's context.

   A dispatched fixer gets the target's change IDs, the ordinary findings with
   their owners, the criteria and context, and every decision. The fixer follows
   `coding-style`, performs no delegation, and fixes each finding's root cause
   on every path its owner holds, searching for those paths itself rather than
   relying on the finding's path set and checking a correction's wording against
   the code before using it; the next review raises paths that later revisions
   hold. It visits owners earliest first: `jj new <owner>`, edit, then
   `jj squash --into <owner>`. When a squash leaves a target revision
   conflicted, it resolves the conflict the same way in that revision, keeping
   the revision's intent. When a fix makes its owner's description inaccurate or
   a finding concerns the description, it composes a replacement from the
   description, the facts, and the fix's diff as `finalize-changes`' Runbook
   step 3 does, formats it with `commit-message format`, validates that exact
   value with `commit-message validate --require-body` and the options
   `references/revision-descriptions.md` sets, and sets it with
   `jj describe <owner> --message "$desc"`. It runs no other VCS mutation,
   touches no revision outside the target, and ends with `jj new <tip>`; the
   next review checks its fixes. Per finding it returns `fixed` only after
   checks pass at the owner (give the revision, commands, tested commits,
   results and relevant conditions), `rejected` with evidence, or
   `needs-decision` with the question. It names any unresolved conflict. Decide
   each `needs-decision` and `rejected` return for later rounds.

4. **Check** what the fixer changed against the recorded commits. No revision
   but `@` may have joined or left `descendants(<target's first revision>)`,
   that revision's parents must keep their commits, `@` must be an empty child
   of the tip, and
   `jj log -r 'descendants(<target's first revision>) & conflicts()'` must list
   nothing. For each target revision whose commit changed,
   `jj interdiff --from <recorded commit> --to <change ID>` must hold only the
   fixes and conflict resolutions the fixer reported, and for each other changed
   revision except `@` it must be empty. Every check the fixer reports for a
   `fixed` finding must have a passing result, and every changed description
   must pass the validation step 3 names. On failure follow Failed checks. A
   `fixed` finding whose diff does not fix it has not landed; the next review
   raises it.
5. Return to step 1.

## Reshape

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

Open with **Decisions to review**: every `taste` decision, then every `evidence`
decision, each as Decisions records it, and offer to apply a different option to
any of them. Then give the outcome, `finished`, `blocked`, `stopped` with its
reason, or `stopped by user`, and the number of reviews, and list the last
review's open findings, the findings set aside with why, each criterion still
`not satisfied` that the user has not accepted, the areas the review left
uncovered and the criteria it could not decide, revisions rewritten, created or
removed, descendants rebased, and where `@` ends. Offer to act on any open or
set-aside finding or unsatisfied criterion.
