---
name: implement
description: >-
  Builds an agreed change in a jj repository, checks the requested behavior and
  lands each concern, then runs diff-fix unless review is deferred. Use when the
  user asks to implement a request, issue, plan, note or spec, to draft or
  iterate without review yet, or says a draft is ready for review. Not for
  fixing findings on other finalized work (use diff-fix), read-only
  investigation or review, Git-only checkouts or publication.
---

# Implement

Establish what would demonstrate success before editing. Build and verify one
concern at a time. Use `finalize-changes` to shape history and `diff-fix` for
independent review and repairs.

## Input

- Take the change from the request and context: the request itself, a file, an
  issue, a note, a plan, a spec, or the conversation.
- Draw from it the outcome, criteria, exclusions, settled decisions, and binding
  requirements such as constraints and prescribed implementation details,
  keeping their wording.
- From a spec in the shape `spec` defines, take `Goal` as the outcome,
  `Approach` as the direction and its pieces as the agreed structure,
  `Acceptance criteria` as the criteria, `Decisions` as settled decisions, and
  `Out of scope` as the exclusions.
- Settled decisions count as user decisions, except those of a spec a handover
  agreed, which count as decisions this session took.

## Review Mode

- A run reviews what it builds unless review is deferred.
- Review is deferred when the user asks to defer it, such as for a draft, a
  spike, or iterating on a change before it is ready. It also stays deferred
  while the branch's bookmark has a deferred run and the user does not ask for
  review.
- In the run's first message to the user, say in one line whether the run will
  review or defer review, and that they can switch it by saying so.
- A bookmark's deferred runs are the runs in the run store, which
  `agent-store dir --workspace <workspace-root> implement` prints, whose
  `run.md` header names the bookmark and records `Review: deferred`, and at
  least one of whose recorded revisions is still in `mutable() & ::<bookmark>`.
  A run whose revisions all left that set, such as earlier work under a reused
  bookmark name or a draft that was abandoned or landed, is ignored.

## Branch

- Start from an empty, undescribed `@` above a linear branch of described
  revisions. Stop otherwise. Work on `mutable() & ::@-` and the revisions you
  add. If the target is elsewhere, ask the user to check out its branch.
- Rewrite only the task's stack and revisions the user names on that branch.
  Check descendants first. Stop before moving unrelated work.
- Keep the task bookmark at the tip and an empty `@` directly above it between
  concerns, when asking the user and at the end.
- **Resumable.** `run.md` holds enough to resume after compaction.

Store:

- After checking that the run can start, run
  `agent-store new --workspace <workspace-root> --dir implement <slug>`, with
  the workspace's absolute root and a short slug for the outcome; it prints the
  new run directory's absolute path.
- On failure, never fall back to the scratchpad or the workspace.
- Never track, publish, or delete the store or a run directory. Invoking this
  skill authorizes writing them and abandoning attempts that did not land.

## Run Record

- Only this session writes `run.md` in the run directory, except where the
  Review section has a later review write there.
- Record decisions and landed results, not routine steps.
- On resume, reread it and reconcile recorded revisions, the bookmark, and the
  working copy with jj before continuing; do not absorb unaccounted-for work.

The record holds:

- a header: workspace path, branch base, bookmark, input source, and, when
  review is deferred, `Review: deferred`, which becomes `Review: done` once a
  review of the run's revisions ends `finished`;
- `Input`: the outcome, criteria, exclusions, settled decisions, and binding
  requirements verbatim, or, for an input file in the run store's `.agent/`
  directory, its path and which sections hold each;
- `Decisions`: each user answer, dated, including a handover; each choice made
  under a handover with the option it rejected, prefixed `handover:`; and each
  decision `diff-fix` takes, prefixed `diff-fix:`;
- `Spec`: the path of the agreed spec and the date the user agreed it or handed
  it over; otherwise, the visible changes the input settles, with evidence from
  `Input`, or an explanation that the work makes none;
- `Revisions`: the remaining concerns in order and, separately, the revisions
  the run landed or changed, with their change and commit IDs, criteria served,
  check commands, results, tested commits and relevant conditions, each
  noticeable choice the agreement did not settle with the option it rejected,
  and unsettled suspected defects. If interrupted, record any unfinished attempt
  and where to find it separately from landed results;
- `Outcome`, written at the end, with `diff-fix`'s outcome appended when a
  review runs.

## Build and verify

1. **Plan the evidence.** Agree on unsettled behavior or costly decisions
   through `spec` before building. For each criterion, identify the result a
   caller can observe and how to check it. Reproduce the symptom or capture the
   baseline before editing when the comparison needs it.
2. **Order the work.** Follow Sequencing in `finalize-changes`. Keep agreed
   milestones and dependencies in order. Identify the owning revision for each
   fix and the parent for each new concern. Record the plan and update it if the
   scope changes.
3. **Build one concern.** Start with a fresh working copy at its target. Have
   the same builder plan, edit and check it. If a user decision, departure from
   scope or change to a piece (see Depth in `spec`) falls outside the agreement
   and any handover, stop before landing. Keep unfinished work separate and show
   the user what needs agreement and why.
   - If delegating, give the agent the path to `run.md`, the authorized target,
     scope, and expected evidence. It edits only the task working copy and does
     not change the revision stack, move the working copy, or delegate further.
     It returns the checked commit, check commands and results, each noticeable
     choice the agreement did not settle with the option it rejected, and any
     unsettled suspected defects, or explains what blocks the change. This
     session owns finalization.
4. **Compare.** Exercise the behavior with the project's tools and run
   applicable repository checks. Compare each observation with its expected
   result. Distinguish failed checks from behavior you could not observe.
   Explain gaps and stop on unresolved failures.
5. **Land.** Check the diff against the agreement and the tested tree. Follow
   `finalize-changes`. After a fold, inspect affected descendants in order,
   resolve conflicts only within scope and check the affected revisions through
   the tip. Never advance with conflicts. Check each milestone at its tip. Reuse
   results only under Evidence and Checks in `diff-review`'s
   `references/reviewer.md`. Update progress before the next concern.
6. **Confirm the outcome.** Check all criteria against the combined result. If
   independent review is deferred, self-review the whole draft once using Trace
   in `diff-review`'s `references/reviewer.md` and its `findings.md`. Fix
   defects and keep any unresolved concerns visible.

## Review

- Review after completing the build if any revision changed and review is not
  deferred. When asked to review a ready draft, go straight to review.
- The review covers the reviewed runs: this run, if any, and the bookmark's
  deferred runs.
- Follow `diff-fix` on the revisions from the earliest mutable one a reviewed
  run created or changed through the tip, with, from every reviewed run
  combined:
  - the criteria: its criteria and binding requirements, and its agreed spec
    from `Spec`, or the visible changes `Spec` records in its place, with each
    criterion a `diff-fix:` decision amended replaced by its amended form;
  - the context: its exclusions and its unsettled suspected defects;
  - the check evidence recorded under `Revisions` and any request for a fresh
    run;
  - the user decisions: its settled decisions that count as user decisions, its
    `Decisions` prefixed neither `diff-fix:` nor `handover:`, and this one:
    fixes, conflict resolutions, and reshapes change only revisions a reviewed
    run could change; a finding or conflict in any other revision needs the
    user;
  - the decisions this session took earlier: its other settled decisions and its
    `Decisions` prefixed `diff-fix:` or `handover:`.
- Record the review in this run's `run.md`, or, when reviewing a ready draft
  without building, in the newest deferred run's.
- When the review ends `finished`, set `Review: done` in the header of every
  deferred run it covered.

## Report

- A stop before `run.md` exists only says why.
- Otherwise write `Outcome`: `done`, `blocked`, or `stopped by user`, then
  append `diff-fix`'s outcome when a review ran.
- After a handover, open with every choice made under it, each with the option
  it rejected and any `diff-fix:` decision that replaced it.
- Report:
  - the result and the landed revisions in branch order;
  - the noticeable choices `Revisions` records, with the option each rejected;
  - the bookmark and checks;
  - any remaining work, conflicts, or unsettled suspected defects;
  - `diff-fix`'s report, or why the review did not run;
  - links to the run record and agreed spec, if any.
- When review stays deferred, end with one line naming the revisions a ready
  review would cover by the change IDs of the earliest and the tip, with their
  count, the bookmark, and the branch base, and saying that calling the draft
  ready reviews it.
