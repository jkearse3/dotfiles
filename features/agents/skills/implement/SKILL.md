---
name: implement
description: >-
  Splits an agreed change in a jj repository into reviewable concerns before
  editing, verifies and lands each in turn, then reviews and fixes the result
  with diff-fix unless the user defers review for a draft. Use when the user
  asks to implement, build, or carry out a change from a request, issue, plan,
  note, or spec, to draft or iterate on a change without review yet, or says a
  draft is ready for review. Not for fixing findings on other finalized work
  (use diff-fix), read-only investigation or review, Git-only checkouts, or
  publication.
---

# Implement

Turn a described change into finalized, independently valid revisions on the
user's current branch, then review and fix them with `diff-fix` unless the user
defers review. This session owns the work and the run record: it agrees what
will change, then builds, verifies, and lands one revision at a time from the
code already landed.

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

## Outcomes

Hold these throughout, choosing the jj commands; when one cannot hold, that
needs the user.

- **One branch.** The run works on the branch `@` sits on (`mutable() & ::@-`)
  plus the revisions it adds. It starts only from an empty, undescribed `@` on a
  linear branch of described revisions; otherwise stop and say why. When the
  request names a revision off that branch, ask the user to check out its
  branch.
- **Valid history.** Every revision the run creates or changes holds one
  concern, is described as `finalize-changes`'
  `references/revision-descriptions.md` requires, and is valid on its own under
  `finalize-changes`' Sequencing. A change lands in a new revision or in the
  existing revision whose concern it belongs to, and later revisions that use it
  are updated to match.
- **Nothing else moves.** No revision off the branch changes. On it, folds and
  conflict resolutions rewrite only the task's stack, plus any revision the
  request names.
- **A bookmark marks the tip.** The task bookmark always points at the branch's
  tip.
- **A clean working copy.** Between changes and when asking the user, as at the
  end, `@` is an empty child of the tip with no unlanded attempt on the branch.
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

## Loop

1. **Confirm the outcome and order.**
   - If the input leaves the behavior or a decision expensive to change later
     unsettled, use `spec` and get agreement before building. Record the
     agreement in `Spec`; it bounds the work.
   - Before editing, read Sequencing in `finalize-changes`. Record each
     independently landable concern in dependency order under `Revisions`,
     preserving agreed milestone boundaries and order.
   - For distinct behaviors that must land together, record what would break if
     either landed first.
2. **Build and verify the next revision.**
   - Edit only the next concern. If you discover another, update the remaining
     order before working on it.
   - Establish the authorized parent or fold target before editing, and put a
     fresh working copy where the change belongs.
   - The same agent plans, edits, and runs the applicable checks, noting any
     defect it suspects but cannot settle; the final review covers the rest.
   - Do not pause between planning and editing unless:
     - a user-owned decision the handover, if any, does not cover remains;
     - the work would add, change, or remove a piece, as `spec`'s Depth section
       defines it, that the agreed `Approach` does not list and no handover
       covers; or
     - the work would depart from the agreement in a way no handover covers.
   - If that happens during editing, stop before landing, keep any unfinished
     work separate from the verified tip, and present the deviation and
     evidence.
   - If delegating, give the agent the path to `run.md`, the authorized target,
     scope, and expected evidence. It edits only the task working copy and does
     not change the revision stack, move the working copy, or delegate further.
     It returns the checked commit, check commands and results, each noticeable
     choice the agreement did not settle with the option it rejected, and any
     unsettled suspected defects, or explains what blocks the change. This
     session owns finalization.
3. **Land, record, and repeat.**
   - Verify that the diff serves the agreed criteria and the checks cover the
     tree that lands, then land it with `finalize-changes`.
   - After a fold, inspect the affected descendants. Resolve conflicts in
     dependency order only within the authorized stack, preserving each
     revision's intent, and rerun affected checks, including at the tip.
   - Do not continue with unresolved conflicts or known failures.
   - Before advancing an agreed milestone, confirm its checks pass at its tip;
     reuse results under Evidence and Checks in `diff-review`'s
     `references/reviewer.md`.
   - Move the concern from planned to landed, record its verification and
     choices, and update any affected entries after a fold.
   - Take the next revision from what is now landed.
   - When no work remains, confirm the agreed criteria. When review is deferred,
     then review the whole draft once for defects as the Trace section of
     `diff-review`'s `references/reviewer.md` traces them, judged by
     `references/findings.md`, fixing what it finds and recording what it cannot
     settle, since no other review may run before the draft is used.

## Review

- Review when the loop ends `done` having created or changed a revision and
  review is not deferred, and, without building, when the user says a draft is
  ready or asks to review it.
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
