---
name: diff-summarize
description: >-
  Summarizes code changes for a revision, commit, jj change ID, bookmark,
  branch, PR, diff command, or working tree as a structured technical summary of
  visible changes and files. Use when the user asks for a summary of changes.
  Not for creating or updating a pull request (use pull-request) or finding
  defects (use diff-review).
---

# Diff Summarize

Analyze code changes and produce a structured technical summary, tuned to the
purpose the request names, such as a PR description, a branch handoff, or a
quick summary, but always technical.

## Execution

1. **Determine the diff command.** Use a runnable diff command from the request
   as given; otherwise derive one from what it describes, such as
   `branch changes`, `working changes`, `PR #42`, `the last 3 commits`, a
   bookmark, or a revision. When the request is empty or the target is unclear,
   ask rather than guess, with examples:

   ```
   What changes should I summarize?

   Examples:
     summarize branch changes
     summarize working changes
     jj diff --from main --to @
     summarize PR #42 for a PR description
     summarize the last 3 commits
   ```

2. **Get the overview.** Run the diff command with `--stat` or its equivalent.
   If the command fails, report the error and stop. If no changes are found,
   return:

   ```markdown
   ## Result: Diff Summary

   ### Summary Target

   <what was summarized>

   ### Review Scope

   No changes found.

   ### Overview

   No changes found.
   ```

3. **Analyze changed files and groups.**
   - Plan groups from the overview's paths, file status, and change size, as a
     hypothesis, not proof.
   - Inspect a file individually when it holds distinct behavior, configuration,
     schemas, migrations, tests, CI/deployment changes, dependency semantics, or
     anything else that needs its own explanation, with the diff command limited
     to that file (such as `--git <file>`) and full file context when needed.
   - Group files that changed for the same reason in a mechanical or repetitive
     way, such as generated, vendored, lockfile, snapshot, fixture, rename-only,
     or formatting-only changes, only after inspecting enough diffs to confirm
     they share purpose, change pattern, and risk profile; otherwise inspect
     them individually.
4. **List the visible changes.**
   - List what the diff adds, changes, or removes that a user, an API client, an
     operator, or the author of another module could notice without reading the
     code.
   - Group them under Data, API, UI, Config, Side effects, Structure, Rules, and
     Dependencies, in that order and only the groups the diff touches. Mark each
     item `+` for added, `~` for changed, or `-` for removed, and give every `~`
     as before → after.
   - Read the declarations themselves, such as migrations, schema files, route
     definitions, exported signatures, configuration options, and manifests,
     rather than inferring them from file names.
   - When the user names a spec, or the summarized revisions came from one,
     start each item that carries out an acceptance criterion with that
     criterion's ID, such as `AC3`, list visible changes no criterion requires
     under `Not in spec`, and list criteria the diff does not carry out under
     `Not built`.
5. **Return the result** exactly in this shape:

   ```markdown
   ## Result: Diff Summary

   ### Summary Target

   <what was summarized>

   ### Review Scope

   <how the diff was inspected, including whether files were reviewed
   individually or grouped>

   ### Overview

   <brief technical summary of the overall diff>

   ### Changes

   <the visible changes from step 4, or one sentence saying the diff changes
   nothing visible>

   ### Files

   - **path/to/file.ext**: What the file does. What changed.
   - **another/file.ext**: File purpose. Specific modifications.
   - **Related files** (`related/files/**/*.ext`): Shared purpose for this
     group. Common change across these files.
   - **Generated files** (`api/**/*.pb.go`, 14 files): Generated API bindings.
     Grouped because the changes are mechanical outputs from the schema update.
   ```

   - **Summary Target:** concrete, such as `branch changes against main` or
     `jj diff --from main --to @`, not a restatement of the prompt.
   - **Review Scope:** for small diffs, that every file was reviewed
     individually; for larger ones, the important files reviewed individually
     and the patterns grouped after confirming them.
   - **Overview:** the technical shape of the whole change, without repeating
     the file entries or writing commit-message rationale such as intent,
     motivation, or risk.
   - **Changes** come before **Files**, because what the diff makes visible is
     what a reader checks first; leave internal changes to Files.
   - **Files:** each entry usually one or two sentences: the file or group's
     role, then what changed, mentioning user-facing impact only when it
     explains the change.
