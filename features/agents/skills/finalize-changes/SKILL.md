---
name: finalize-changes
description: >-
  Shapes verified working changes or authorized mutable history in a jj
  repository into independently valid revisions, one reviewable concern each,
  leaving a clean working copy. Use when verified changes are ready to commit or
  when existing history in the task's stack needs shaping. Not for producing or
  repairing repository content, verification, review, publication, or releases.
---

# Finalize Changes

Split, squash, order, and describe verified changes by concern, keeping the
final tree unchanged.

## Input

- Target: `@`, or an explicit revset, revision, or task-owned bookmark range
  within the task's stack. Never infer a rewrite boundary from unrelated
  ancestry.
- "Single revision", "describe only", and "do not split" mean one revision.
- Stop if the changes are unverified or still in progress, the target is empty
  or has descendants outside the task's stack, or its base or boundary is
  ambiguous.

## Runbook

1. Record the target tip's commit ID as `old_tip`.
2. Propose revisions that satisfy Sequencing; existing boundaries and order are
   not constraints.
   - If a requested single revision combines separable concerns, ask to narrow
     it or allow more.
   - If no arrangement makes every revision valid, stop without mutating; never
     change content to make one valid.
3. Before composing each description, reread
   `references/revision-descriptions.md`, even if read earlier; never work from
   memory or a summary. Write from the diff; supplied context may explain why
   but is never text to copy.
4. Shape the revisions, structure first, then descriptions:
   - `jj split -r <rev> -m "$desc" <paths>`; the remainder needs its own
     description.
   - For shared files, use a noninteractive diff tool with `jj split --tool` to
     select just the changes for the first revision.
   - `jj squash --from <src> --into <dst> -m "$desc"`.
   - Reorder with `jj rebase -r <rev> --insert-after|--insert-before <rev>`;
     never `--source`, and never across a merge or outside the target.
   - `jj describe -r <rev> -m "$desc"`.
5. Check the tree: `jj diff --from "$old_tip" --to <new-tip> --summary` must
   print nothing and succeed. Otherwise finalization is incomplete.
6. Move the task's bookmark, and no other, to the final tip; stop if it has
   none.
7. If the target ended at `@`, run `jj new <final-tip>`; otherwise confirm the
   original working-copy revision is still empty.
8. Report the base, each revision's change ID, commit ID, and full description,
   the tree check, verification gaps, and any conflicts.

## Sequencing

- Give each independently reviewable concern its own revision. If one concern
  can land first and leave a valid revision, separate it from the next even when
  they touch the same files.
- Independently valid: if history stopped there, it builds, passes checks, and
  is safe to deploy.
  - Interfaces stay usable by consumers it cannot update, and persisted state
    stays usable or is migrated within it, unless the user approved the break
    and the description declares it.
  - Reach validity by ordering, not new mechanisms: internals before what
    exposes them, a replacement safeguard before removing the original.
- Give each behavior change a user or caller would notice its own revision when
  it can land alone.
- Put a behavior-preserving refactor in its own revision, just before the first
  one that relies on it.
- Keep mechanical changes (renames, moves, formatting, dependency bumps) apart
  from logic changes.
- Put supporting tests, docs, configuration, migrations, and revision-local
  fixes in the earliest revision that needs them, never in their own.
- Order dependencies first, then simpler before more complex.
- Never split merely because files differ by type or layer.

## Boundaries

- Always pass `-m` for descriptions. Never open an interactive editor or
  selector.
- Stop rather than absorb, discard, or move unrelated working changes.
