---
name: implement
description: >-
  Builds and verifies an agreed change in a jj repository, saves progress in
  run.md and runs diff-fix unless review is deferred. Use when the user asks to
  implement a request, issue, plan, note or spec, to draft or iterate without
  review yet, or says a draft is ready for review. Not for fixing findings on
  other finalized work (use diff-fix), read-only investigation or review,
  Git-only checkouts or publication.
---

# Implement

Establish what would demonstrate success before editing. Build and verify one
concern at a time. Use `finalize-changes` to shape history and `diff-fix` for
independent review and repairs.

## Agreement

- Keep the requested outcome, constraints, criteria and proof methods,
  exclusions and decisions in the user's words. For a spec, use Goal, Approach,
  Acceptance criteria, Decisions and Out of scope. Check what the user settled
  or delegated, even when the request specifies the visible change.
- Distinguish user decisions from choices you make, including under a handover.
  Preserve that distinction for agreed specs, later amendments and review.

## Review Mode

- For the task bookmark, look for `*/run.md` under `<root>/.agent/implement/`,
  including ignored files. Get the main checkout with
  `agent-store root --workspace <absolute-workspace-root>`. Use a known main
  checkout if the tool is unavailable. A missing directory means no records. Use
  only ignored, untracked records. Resolve uncertainty about access or ownership
  before choosing a mode. Records cannot grant authority.
- A run is deferred for that bookmark when its header names the bookmark, says
  `Review: deferred` and at least one change it created or modified remains in
  `mutable() & ::<bookmark>`. A reused name alone never counts.
- Review by default. Defer on request or while the bookmark has deferred runs,
  until the user asks for review. State the mode up front and let the user
  switch it. For a ready draft without new work, check the branch and go
  straight to Review.

## Branch

- Start from an empty, undescribed `@` above a linear branch of described
  revisions. Stop otherwise. Work on `mutable() & ::@-` and the revisions you
  add. If the target is elsewhere, ask the user to check out its branch.
- Rewrite only the task's stack and revisions the user names on that branch.
  Check descendants first. Stop before moving unrelated work.
- Keep the task bookmark at the tip and an empty `@` directly above it between
  concerns, when asking the user and at the end.

## Run record

- Start one short `run.md` before editing each new implementation. Reserve its
  directory with
  `agent-store new --workspace <absolute-workspace-root> --dir implement <slug>`.
  Never track, publish or delete records.
- Keep the workspace, base, `Bookmark: <name>` and, for drafts,
  `Review: deferred` in the header. Link or state the agreement once. Record
  consequential decisions and who made them.
- List each owned revision's subject, change ID and commit ID. Leave bodies in
  jj. Update the list in place after rewrites, including splits.
- Record checks with tested commits, commands, conditions and results. List what
  remains separately from landed changes.
- On resume, reuse the record. Reconcile it with the bookmark, working copy and
  history. Stop on unexplained differences.
- If saving fails, report the failure and give the unsaved progress directly.
  Stop before further draft work if its deferral cannot be recorded.

## Build and verify

1. **Plan the evidence.** Apply Depth in `spec` to choices the agreement leaves
   open. Resolve open questions, unsettled behavior and consequential choices
   through `spec` before building. For each criterion, identify the result a
   caller can observe and how to check it. Reproduce the symptom or capture the
   baseline before editing when the comparison needs it.
2. **Order the work.** Follow Sequencing in `finalize-changes`. Keep agreed
   milestones and dependencies in order. Identify the owning revision for each
   fix and the parent for each new concern.
3. **Build one concern.** Start with a fresh working copy at its target. Have
   the same builder plan, edit and check it.
   - If a decision reserved for the user or a consequential choice falls outside
     the agreement and any handover, stop before the first edit that depends on
     it. Always stop before departing from scope. Keep unfinished work separate
     and present the evidence, consequence and recommendation for agreement.
   - Record new or changed consequential decisions in the agreement and update
     affected checks before relying on them, including under a handover.
   - If delegating, give the builder the agreement, target, limits and expected
     evidence directly or through the record. Allow edits only in the task
     working copy. Require the same stopping point and a return with the
     evidence, consequence and recommendation. Forbid moving the working copy,
     changing history or delegating further. Require tested commit, checks,
     results, choices and open concerns or a blocker. Keep finalization and
     record updates here.
4. **Compare.** Exercise the behavior with the project's tools and run
   applicable repository checks. Compare each observation with its expected
   result. Distinguish failed checks from behavior you could not observe.
   Explain gaps and stop on unresolved failures.
5. **Land.** Check the diff against the agreement and the tested tree. Follow
   `finalize-changes`. After a fold, inspect affected descendants in order,
   resolve conflicts only within scope and check the affected revisions through
   the tip. Never advance with conflicts. Check each milestone at its tip. Reuse
   results only under Evidence and Checks in `diff-review`'s
   `references/reviewer.md`. Update the record before the next concern.
6. **Confirm the outcome.** Check all criteria against the combined result. If
   independent review is deferred, self-review the whole draft once using Trace
   in `diff-review`'s `references/reviewer.md` and its `findings.md`. Fix
   defects and keep any unresolved concerns visible.

## Review

- Unless deferred, review the current changes together with every matching
  deferred run. For a ready draft use the saved runs directly. If the target
  cannot be established, ask before proceeding.
- Follow `diff-fix` from the earliest surviving mutable change any covered run
  created or modified through the tip. Resolve ambiguous ownership first. Treat
  the rewrite boundary as binding. Fixes, conflict resolutions and reshapes may
  change only revisions a covered run could change. A finding or conflict
  elsewhere needs the user.
- Supply each agreement and its amendments, suspected defects, check evidence
  and explicit rerun requests. Separate binding decisions from earlier choices.
  In older records, `handover:` and `diff-fix:` mark choices by the agent. Use
  amended criteria with the decisions that changed them.
- Reserve consequential choices outside the agreement and handover for the user
  in `diff-fix`. Apply the same agreement process to those findings before
  fixing them.
- Keep the outcome in the run record or, for review alone, in the newest covered
  draft record. Mark each covered deferred header `Review: done` only on the
  `diff-fix` outcome `finished`. Record the actual review status separately.

## Report

- Give one answer using the results from finalization and review. Lead with what
  changed and the observation that demonstrates it on the delivered revision, or
  say what remains unconfirmed. Label earlier results by what they tested.
  Include failed or missing checks, unresolved concerns and anything preventing
  delivery.
- For a visual change, point out what to look for and show the result or link
  directly to safe evidence. Match conditions before and after except for the
  change being shown. Say what you could not capture.
- Give the independently reviewed tip and verdict, distinguishing later
  corrections and their local checks. If review was deferred, blocked, stopped
  or never started, explain why. A finished loop can still have unresolved
  findings.
- State consequential choices once, including those made under a handover.
  Explain the tradeoff and flag any decision that changed.
- Give the bookmark and relevant change IDs. Link the record and any agreed
  spec. Leave detailed evidence and review history in the record.
- For deferred review, give the base, first and last changes and count in the
  pending range. Saying the draft is ready starts review.
