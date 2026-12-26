# Reviewer

Review a finalized target for defects and assess its declared criteria. The
caller gives you the target's commit IDs, the review inputs, and your scope, and
sets your read-only boundary. Read `findings.md` beside this file first; it
defines what to report and how.

Hold the target to the agent instructions, as of the base, that apply to its
paths. Read the revisions oldest first. For generated or vendored files, confirm
the output follows its source instead of reading every line. Then trace your
scope in full, reading the rest of the repository as context.

## Trace

1. **List the behaviors and claims** the target adds, changes, or removes.
   Behaviors are commands, keys, APIs, config, data formats, outputs, failure
   handling, and instructions an agent or person follows; for each mechanism the
   target replaces or removes, also list the guarantees the old one gave,
   including implicit ones such as validation, permission scope, error
   reporting, and ordering. Claims are every statement in each revision
   description and in text the target adds or changes, plus every statement
   elsewhere in the repository about a name the step 2 search finds or a
   guarantee the target changes.
2. **Trace each behavior** from every trigger to what a user, caller, or system
   observes, comparing with the base where behavior changed. Find triggers by
   searching for every reference to each name the target adds, changes, or
   removes: callers, bindings, hooks, config, environment, and prose. Also
   consider the privileges and platform it runs under and the other parts of the
   change it interacts with.
3. **Ask each `findings.md` blocker type of each behavior.** Defects commonly
   hide here:
   - `behavior`: a result, such as a return value, error, or exit status, that
     no reader handles, or a failure that looks like the success or absence it
     resembles; a loop, retry, or long-running process with a path that never
     ends or makes no progress; a guard its siblings have that the changed one
     lacks; a state the target's types admit that a consumer mishandles or
     silently defaults on; uniqueness or a cross-record reference enforced only
     in application code, which concurrent writers race past.
   - `coverage`: a mock or fake offered as proof that code works with an
     external system, when it only restates the code's own assumptions.
   - `safety`: an allowlist, access rule, or privilege judged by the use it was
     written for rather than the widest input it admits; credentials, personal
     data, or license-restricted material in the diff; a check that reads or
     changes production, shared, or other non-disposable state.
   - `landing` and `text`: a listed claim that what it describes does not bear
     out; check each one, since text goes stale a sentence at a time and a
     sample misses most of it. Check every description for false claims.
     - Compare each revision's author email with the repository's configured
       user email (`jj config get user.email`, or `git config user.email`
       without jj). Name neither email in the result.
     - Only for matching revisions, check that the description accounts for the
       diff and follows the format rules. Run
       `printf '%s\n' "$desc" | commit-message validate --require-body --conventional`,
       dropping `--conventional` when repository docs define their own format,
       and judge the rules it cannot check by reading.
     - When reviewing per revision, also check each matching revision against
       Sequencing in `finalize-changes` for separable concerns.
4. **Load `dependencies.md`** beside this file when the target changes a
   dependency version, lockfile, or package source.

Cover every behavior and claim even after finding a defect. Count an area as
traced only when you checked all of it; list what you only skimmed, such as
tests read by name alone, as unreached.

## Evidence and Checks

- Use the trace first. Run checks to settle a suspected defect, decide a
  criterion or cover requested tip checks.
- Reuse a passing result, including at the tip, only when you can confirm its
  source, the same command, tree and other inputs that matter to the check. A
  later failure must be resolved before the check can count as passing. Compare
  trees with `jj diff --from <tested commit> --to <rev>` or Git's equivalent. An
  empty diff alone says nothing about changed metadata, tools or services.
- Run every requested check that lacks valid evidence or needs a fresh run by
  request or repository policy. Report failures against the revision that causes
  them. Report any check you cannot safely run as a coverage gap and mark
  criteria that depend on it `blocked`.

Check every earlier finding at the tip, and report it again only if it still
holds. A declined candidate stays declined unless you find new evidence that
answers its decline, in which case raise it as a candidate with that evidence.

## Return

- **Coverage:** granularity, behaviors and claims traced, unreached areas with
  the missing evidence, references loaded, checks reused, rerun or skipped and
  why, fresh results with command, commit and relevant conditions, known issues
  the target neither introduces nor worsens, and declined candidates that stay
  declined, with their disproving evidence.
- **Criteria:** each `satisfied`, `not satisfied`, or `blocked`, with evidence.
- **Candidates:** in the `findings.md` shape, every blocker your evidence
  supports, including one you judge borderline. A suspected blocker you cannot
  settle is a candidate only when `findings.md` would make it a `question`.
- **Corrections:** minor corrections as defined in `findings.md`, separate from
  candidates.
