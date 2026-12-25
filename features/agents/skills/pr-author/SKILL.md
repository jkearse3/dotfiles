---
name: pr-author
description: >-
  Drafts, creates, or updates a GitHub pull request from finalized Git or jj
  work. Use when asked to prepare a PR title or description, publish a draft or
  ready PR, or refresh an existing PR's title and body to match its represented
  changes. Not for summarizing changes without preparing a PR (use
  diff-summarize), addressing review comments (use pr-feedback), or reviewing a
  PR (use pr-review).
---

# PR Author

Produce an accurate review surface for finalized work. Draft presentation
without mutation unless the user explicitly requests PR creation or an update to
an existing PR.

## Request

Infer and confirm:

- **Operation**: draft, create, or update.
- **Target**: repository, base, head, and existing PR when applicable.
- **Presentation fields**: title and body. A generic request to refresh or
  update PR presentation includes both; a field-specific request changes only
  that field.
- **Publication intent**: preview only, create as draft or ready, or mutate an
  existing PR.

Interpret authority as follows:

- “Draft,” “prepare,” or “write” a PR title or description authorizes preview
  only.
- “Open” or “create” a PR authorizes pushing the finalized task head, by force
  when its remote branch holds revisions since rewritten, and creation of a
  draft PR.
- “Open” or “create” a ready PR additionally authorizes ready-for-review state.
- “Update,” “revise,” or “refresh” an existing PR authorizes changing only the
  requested presentation fields. It does not authorize pushing commits or
  changing other PR state or metadata.
- An explicit combined request to publish finalized commits and update their PR
  authorizes both operations, in that order.
- Do not request redundant confirmation when the operation, target, fields, and
  publication intent are unambiguous. Stop when any of them is materially
  ambiguous.

## Runbook

1. Establish the task-owned head, intended base, publication state, and
   operation from local history and explicit context.
2. Locate any PR associated with the head branch and inspect its state, URL,
   base, head, title, body, and base/head commit identifiers. Do not assume that
   branch-name association alone identifies the intended PR when history or
   remotes are ambiguous.
3. Resolve the represented change set:
   - For an unpublished draft or new PR, inspect the complete local commit range
     and effective diff from the selected base to the finalized head.
   - For an existing PR, inspect the effective diff between the PR's remote base
     and remote head. Unpushed local commits are not represented by the PR.
4. Require finalized work, and block on unrelated, unexpected, or
   uncertain-ownership work in the represented change set:
   - In Git, require a clean worktree and index.
   - In jj, require the task bookmark to identify the finalized tip and the
     active working revision to contain no unfinalized task changes.
   - Block on any unfinalized work in the represented change set.
5. In jj, look for runs under `<root>/.agent/implement/`, where `<root>` is what
   `agent-store root --workspace <workspace-root>` prints, since that lookup
   writes nothing. When the head bookmark has a deferred run there, as
   `implement`'s Review Mode defines one, warn the user in the result that the
   draft was never reviewed and offer to review it with `implement`. Never block
   or pause on it, or start the review unasked.
6. Compose presentation according to the sections below.
7. Read and follow exactly one procedure:
   - `procedures/draft.md` to preview presentation without remote mutation.
   - `procedures/create.md` to push a finalized head and create a PR.
   - `procedures/update.md` to change title, body, or both on an existing PR.

## Base and Head

- Derive stacked ancestry from the local revision graph rather than assuming the
  repository default branch.
- Select a base in this order:
  1. An explicit user-selected base.
  2. The local branch or bookmark directly beneath the task stack.
  3. The repository default branch only when the task is directly based on it.
- For creation, require the selected base to have a matching remote ref at the
  expected revision. Block when it is unpublished, stale, detached, anonymous,
  or ambiguous. Never publish or repair the base automatically.
- For an existing PR, its remote base and head define the represented change
  set. Do not silently retarget the base, substitute a local diff, or describe
  commits that the PR does not yet contain.

## Convention Discovery

Determine title and body conventions using this precedence:

1. Explicit user instructions
2. Explicit repository instructions and PR templates
3. The defaults in this skill
4. Historical PR sampling only when explicitly requested or when repository
   guidance is ambiguous, contradictory, or refers to undocumented examples

When historical sampling is necessary:

1. Inspect up to five recent merged PRs authored by the authenticated GitHub
   user.
2. If none exist, inspect up to five recent merged repository PRs, preferably
   from different authors.
3. Infer a convention only when the sample is reasonably consistent.

- Use history only for presentation conventions. Never infer issue ownership,
  reviewers, labels, milestones, projects, or workflow metadata from prior PRs.
- Preserve the required structure of a repository PR template.

## Title

- Follow an explicit repository title convention when one exists. Otherwise
  write a concise imperative statement describing the merged outcome:

  ```text
  Prevent duplicate notification delivery
  Simplify configuration resolution
  Update development dependencies
  ```

- Do not add a Conventional Commit prefix unless repository evidence calls for
  one.
- When the work is reliably bound to an external ticket, use:

  ```text
  <TICKET-ID> - <imperative merged outcome>
  ```

- Treat a ticket as bound only when established by explicit user or repository
  instructions, current branch or bookmark metadata, or accessible issue-tracker
  metadata identifying the current branch. Commit-message references alone do
  not establish issue ownership. Never infer a ticket from a bare number.

## Body

Follow a repository PR template's structure when one exists, keeping each
section it requires and applying the rules below to its matching sections.
Otherwise use these sections in this order, omitting any whose rule says to.

### Summary

- Lead with the problem or need, then the outcome, in one or two short
  paragraphs; one sentence suffices for routine work.
- Add context the title lacks.

### What's Changed

- List what a reviewer must know about behavior, architecture, or
  implementation, not the files changed.
- Group by revision only when the revisions are meant to be reviewed separately.
- Omit when the summary already says it all.

### Review Guide

- Say where to start, whether to review by revision, what is mechanical, and
  what needs close reading.
- Omit when a reviewer can read the diff top to bottom as one concern.

### Verification

- List each check and what it showed, and name any changed behavior no check
  covered.
- Use only evidence about the exact represented content: results observed in the
  current session, exact-head evidence in context, or results the user supplied.
- Never infer a pass from the presence of tests or configuration, or reuse
  evidence after the content changes.
- Omit without such evidence; if a template requires the section, stop and ask
  for public wording.

### Risks and Rollout

- Name each failure that review and tests would not catch and what it affects,
  such as a migration that locks a busy table or a default existing users
  inherit.
- Pair each with what contains it, such as deploy order, a flag, backward
  compatibility, or rollback, and say when rollback cannot undo it.
- List each step someone must take before, during, or after merging.
- Omit when nothing qualifies and merging is the whole rollout; never pad it
  with generic caution.

### Screenshots

- Include only images the user supplies.
- Omit when the user supplied none; for a UI change, tell the user instead of
  adding a placeholder.

### Related

- Link the parent PR of stacked work and any PR this supersedes or leaves
  follow-up work to.
- Link a ticket only when bound, as Title defines it. Use closing language only
  when repository instructions, tracker integration, or the user establish that
  merging closes it.
- Omit when there is nothing to link.

### Existing Body

For an existing PR, reconcile its current body with the represented changes
rather than blindly regenerating it:

- Preserve required template structure, compatible manually authored context,
  issue links, and checklist state.
- Revise or remove generated claims that are stale after the scope change.
- Do not silently discard content whose ownership or continued intent is
  uncertain; identify the ambiguity instead.

## Boundaries

- Support GitHub repositories through `gh` and repositories using jj or Git.
- Do not edit source files, implement or repair changes, create commits, rewrite
  history, finalize work, run tests, wait for CI, report CI status, merge or
  close PRs, manage reviews, or delete branches.
- After creation, change only title or body through the update procedure. Do not
  change base, draft/ready state, reviewers, assignees, labels, milestones,
  projects, or other metadata.
- **Force push**, when the remote head is not an ancestor of the finalized local
  head:
  - Push only when every remote commit missing from the local head is one the
    local history rewrote, as when the remote head is a commit the local branch
    held before the rewrite according to Git's reflog or jj's operation log.
    When a remote commit is neither in the local head nor rewritten by it, stop
    and report those commits.
  - Authority to push the branch covers forcing it, except over a commit by
    someone other than the configured user: without approval to overwrite that
    commit, stop and report it.
  - Push through `jj git push`, which refuses when the remote bookmark moved
    from its last fetched position or the local bookmark is conflicted, or Git's
    `--force-with-lease=<branch>:<remote-head-oid>` with that inspected remote
    head as the expected oid.
- Use safe non-interactive input for bodies rather than interpolating Markdown
  through an unsafe shell command.
