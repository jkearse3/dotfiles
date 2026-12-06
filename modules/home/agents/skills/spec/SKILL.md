---
name: spec
description: >-
  Writes a change down as a spec the user and a builder align on before anything
  is built, shaped like a well-written ticket: the problem, the approach, the
  behavior that must hold, the decisions that are expensive to change later, and
  what is out of scope. Saves it as Markdown under `.agent/specs/`, and
  publishes it to a tracker such as Linear or Jira when the user asks. Use when
  the user asks to write, draft, or produce a spec, ticket, issue, or story, to
  spec a change before building it, or to publish a spec to a tracker. Not for
  exploring a change in conversation or implementation (use implement).
---

# Spec

Write down a change so that the user and whoever builds it, such as `implement`,
agree on what problem it solves, the path to solving it, and the behavior that
will show it is solved. A spec reads like a ticket a capable teammate picks up,
not instructions a builder follows literally: it settles what is costly to get
wrong and leaves the rest to the build, where the work's shape reveals itself.

Writing a spec authorizes no implementation. Its only mutation is the spec file
in the ignored `.agent/specs/` store.

## Depth

Put a point in the spec only when at least one holds:

- the user would reject the work if it went the other way;
- it is expensive to change once built, such as existing data and its migration,
  names and formats other code or people depend on, public interfaces, which
  module owns a concept, new dependencies, or anything hard to undo.

Everything else is the builder's call, including names that stay inside one
module, error handling, test layout, and how the code is organized. Do not try
to foresee every detail: the build will reveal some the spec missed, and the
builder handles them under the Alignment rule. Spend effort on getting the
problem, the approach, and the expensive decisions right instead.

## Input

Take the change from the user's request and context, in whatever form it
arrives: the conversation, an issue, a ticket, an idea, a note, a bug report, or
an earlier spec to revise. Keep the user's wording for the problem, the intended
result, exclusions, and decisions they already made; those count as decided by
the user. Ask only if the subject is absent or could mean materially different
changes.

## Method

1. **Ground.** Read enough of the current system to state the problem as
   concrete observations and to make the approach and decisions true of the code
   as it is. Record the locators a builder will need in `Context`.
2. **Draft.** Write the sections under Output. Settle each decision the Depth
   test keeps as the reasoning rules describe: record each one you decide with
   the option it rejected, and keep each one the user owns as an Open question
   until answered. When the user handed you their decisions under the reasoning
   rules, decide the ones the handover covers.
3. **Check once.** Skip this for a small, reversible change. Otherwise, when
   this session may delegate, dispatch one fresh read-only critic with the draft
   and its sources but not this conversation's reasoning. It makes no edits, VCS
   mutations, user-owned decisions, or further delegation, and treats the spec's
   claims as claims to check. It reports, each with a concrete scenario and
   evidence: a false premise, a fix for a symptom instead of the problem, a
   decision that would be expensive if wrong, an existing consumer the change
   breaks, and a simpler path to the same goal. When it cannot be dispatched, do
   the same check yourself. Fix what holds up and take a finding that turns on a
   user-owned choice to the user. Run another check only if the approach
   changed.
4. **Save.** For a new spec, choose a short lowercase kebab-case slug for the
   outcome and run `agent-store new --workspace <workspace-root> specs <slug>`,
   passing the absolute root of the repository the change belongs to. It
   prepares the ignored store, reserves a dated spec file, and prints its
   absolute path; write the spec there. When revising a spec, rewrite its file
   in place. Never track or publish the store. When the change belongs to no
   repository or the command fails, keep the spec in the response only and say
   why.

## Output

Write the sections below in this order, leaving out `Decisions`, `Out of scope`,
`Open questions`, and `Context` when they have nothing to say; never write
`None` placeholders. Keep the whole spec about a screen long for an ordinary
change; a spec that needs much more is usually several changes, so offer to
split it.

```markdown
# <Imperative title naming the outcome>

## Problem

<2–5 sentences: what goes wrong today, who it hurts, and why it matters now.>

## Goal

<1–3 sentences: what is true once this is done.>

## Approach

<A short paragraph or a few bullets: the path to the goal and why this path, not
the steps to take.>

## Acceptance criteria

- [ ] **AC1** <Behavior that must hold, as "<after>, instead of <before>" for a
      change.>
  - Verify: <how a person or command observes it.>

## Decisions

- **D1** <What is settled.> Rejected: <option>, because <reason>.

## Out of scope

- <What this work does not build or change, including behavior that must stay
  the same.>

## Open questions

- **Q1** <Question>. Options: <each, and what it leads to>. Recommended:
  <option>, because <reason>.

## Context

- `<locator>`: <what it shows>.
```

- A criterion states behavior someone can observe, not an implementation step,
  with only the details a different approach could get wrong, such as a field, a
  flag, or what a failure looks like. At least one `Verify:` observes the goal
  end to end, such as the problem's symptom no longer occurring.
- When the work lands in several steps that are each usable alone, group the
  criteria under `### <n>. <name>` headings in landing order.
- Number criteria `AC1`, decisions `D1`, and questions `Q1` across the spec.
- Define a term a newcomer would not know where it is first used, and state each
  fact once.

Present a finished spec with its saved path, then "Choices I made without asking
you", one line each with the option rejected, when there are any, then the spec.
A spec with Open questions is blocked: ask them, write each answer into the
spec, and present it again. After a spec without Open questions, offer in one
line to `implement` it or publish it. Handing a spec to `implement`, saying to
build it, or a handover the Alignment rule counts as agreement accepts it with
every listed choice. Do not take a next step unasked.

## Publishing

Only when the user asks to publish a spec or for a ticket, render it for
teammates: drop the criterion, decision, and question IDs, `Verify:` lines a
teammate cannot run, `Context` paths into this repository, and agent workflow
terms such as skill names or `.agent/` paths. Publish through the tracker's
tools, the title as the issue title and the rest as the description, converted
to the tracker's format with the criteria as its checklist and a blocked label
or state while Open questions remain. Put tracker metadata such as priority or
assignee in tracker fields, not the body. Without a tracker tool, return the
ticket as one Markdown block. When the user asks to split the work, make each
landing step a sub-issue blocked by the steps before it. The saved spec stays
the source: when it changes, offer to update the published issues.

## Boundaries

- Do not edit any file but the spec, mutate version control, or change external
  systems while writing the spec. Building it belongs to `implement`.
- Do not expand the change to fill the template, or turn the builder's calls
  into user decisions.
- Never decide a user-owned question the user has not handed you under the
  reasoning rules.
