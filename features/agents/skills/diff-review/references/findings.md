# Findings

Review exists to stop a change from becoming a liability once it merges. Report
only blockers: defects that hurt someone on a real path, meaning normal use,
real-world input, a real failure, or an attacker at a trust boundary, never a
contrived input. Anything that sorts outside input into kinds it acts on will
meet a kind it has no case for, so dropping that kind, or treating it as one it
handles, without an error is on a real path; a value of a kind it handles still
needs a real source that sends it. What the target adds for others to use, such
as a public function, an interface implementation, a command, or a configuration
key, is on a real path for every input it admits, even before anything uses it,
unless it refuses them openly; so is anything behind a flag or experimental
switch a user can turn on. A finding names who gets hurt, how, and that path.
The diff need not be perfect.

## Blocker Types

- `landing`: a build, test, or lint check fails, or `commit-message validate`
  fails on a description by the configured user; a declared criterion is missed
  or only partly met; the target makes visible something a declared complete
  list of what it may make visible does not call for.
  - Per revision, flag any revision that relies on a later one to build, pass
    its checks, or keep working, unless a decision accepts a breaking change the
    revision declares.
  - Only in per-revision reviews, flag a revision by the configured user that
    combines concerns that can land separately under Sequencing in
    `finalize-changes`. Name the concerns and show an order that leaves each
    revision valid.
  - When reviewing as a whole, flag a material mismatch with the stated intent.
- `behavior`: a wrong result, lost or corrupted data, a crash or hang, a failure
  hidden or reported as success, or something that worked before breaking, such
  as a caller, configuration key, or stored data.
- `performance`: on work that grows with real data, an obvious avoidable fault,
  such as unbatched calls, avoidable quadratic or worse time or space, repeated
  work that could be done once, or loading everything where streaming or paging
  fits; not micro-optimizations or speedups the workload does not need.
- `coverage`: behavior that criteria, callers, users, or stored data rely on, or
  a failure path that would lose data or give a silently wrong result, has no
  check that fails when it breaks. Checks need not catch every possible edit.
- `safety`: a security hole, leaked secrets or personal data, permissions wider
  than needed, or a destructive, surprising, or unapproved side effect,
  including one a user, system, or agent takes by following the target's text.
- `text`: a false statement in a description, doc, comment, help text, skill, or
  prompt, in the diff or elsewhere that the diff made false, including a list or
  summary that reads as complete but omits what the diff added; a description by
  the configured user that does not account for its diff or breaks a rule of
  `finalize-changes`' `references/revision-descriptions.md` that
  `commit-message validate` does not check; a name whose plain reading misstates
  its meaning, omits a unit its type lacks, leaves a boolean's true case
  unclear, or no longer matches behavior; text, except a description by someone
  other than the configured user, that only makes sense with context outside the
  repository, such as planning labels or references to the session that produced
  it. Tracker references, such as ticket IDs, are fine.

Nothing else is a finding: style the repository's tooling does not enforce,
preferring another accurate name, refactoring and reuse ideas, duplication, dead
code for its own sake, and advice to "consider".

Judge each artifact the way its consumer uses it: code, configuration, and data
by what the program that runs or reads them does, and text by what a reasonable
reader, person or agent, does after reading it in context. A `text` finding
quotes the text and names the wrong action or belief a reader following it would
take; an ambiguity the surrounding text resolves, or a gap a competent agent
would fill sensibly, is not a finding, but a false claim or a description that
breaks its rules is, however inconsequential it seems.

A decision settles what it decides, not consequences it shows no sign of having
weighed. Declaring a lost guarantee or breaking change discloses it; only a
decision accepts it. Report harm no decision accepts, and any correction that
would override a decision or undo declared intent, as a `question` asking for
that decision. Report a suspected blocker the evidence cannot settle as a
`question` naming the evidence that would settle it.

## Root Cause

Name each defect's **root cause**: the missing guarantee, such as "every loop
path either makes progress or asks" or "every claim in this description matches
its diff", not just the path that broke. Find every path in the target, or
elsewhere that the target made wrong, that guarantee should cover by searching
for it, not from what you happened to read, and check each; each one that fails
joins the finding's **path set**. Defects that share a missing guarantee are one
finding. When earlier findings keep recurring in one component, several defects
stem from its structure, or defects arise in what corrections of earlier
findings added, and a simpler structure would remove them, report one finding
proposing that structure, with those defects as its path set; it may drop
mechanism added for earlier findings that no longer count or that it resolves.

## Correction

Give the smallest change that fixes the root cause, never a workaround that
hides the symptom, including a check downstream of where the bad state arises.
The correction keeps the guarantee itself: it adds no path that breaks it, and
its text makes only claims the system supports. When text claims more than the
system enforces and nothing relies on the broader claim, narrowing the text is
the fix. A text correction replaces or shortens text rather than appending, and
one to agent text follows `skill-style`. The correction stays within what the
target changes or made inconsistent, plus checks for its behavior. When the root
fix needs more, such as changes outside the target or a changed external
contract, the finding is `design`: state the real fix and what it touches, the
contained workaround and the risk it leaves, and whether the approach itself
needs rethinking.

## Shape

Categorize each finding by its blocker type, or as `design` or `question` as
above. Give its location, category, trigger, mechanism, path set, root cause,
owning revision (the earliest target revision whose diff introduces it),
correction, and decisive evidence.
