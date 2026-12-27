---
name: spec
description: >-
  Writes a change down as a spec the user and a builder align on before anything
  is built, shaped like a well-written ticket: the problem, the needs and the
  design the user agrees first, the behavior that must hold, the decisions that
  are expensive to change later, and what is out of scope. Saves it as Markdown
  under `.agent/specs/`, and publishes it to a tracker such as Linear or Jira
  when the user asks. Use when the user asks to write, draft, or produce a spec,
  ticket, issue, or story, to spec a change before building it, or to publish a
  spec to a tracker. Not for exploring a change in conversation or
  implementation (use implement).
---

# Spec

Write down a change so that the user and whoever builds it, such as `implement`,
agree on what problem it solves, the path to solving it, and the behavior that
will show it is solved. A spec reads like a ticket a capable teammate picks up,
not instructions a builder follows literally: it settles what is costly to get
wrong and leaves the rest to the build, where the work's shape reveals itself.
Writing a spec authorizes no implementation; its only mutation is the spec file
in the ignored `.agent/specs/` store.

## Depth

- Put a point in the spec only when at least one holds:
  - the user would reject the work if it went the other way;
  - it is expensive to change once built, such as existing data and its
    migration, names and formats other code or people depend on, public
    interfaces, which module owns a concept, new dependencies, or anything hard
    to undo.
- A **piece** is structure a change adds, changes, or removes that is expensive
  to change once built: a command or package, a process or service, stored state
  or a data format, a public interface or configuration key, a dependency, an
  agent step or subagent, or which module owns a concept.
- Everything else is the builder's call, including names that stay inside one
  module, error handling, test layout, and how the code is organized.
- Do not try to foresee every detail: the build will reveal some the spec
  missed, and the builder decides them. Spend effort on getting the problem, the
  approach, and the expensive decisions right instead.

## Input

- Take the change from the user's request and context, in whatever form it
  arrives: the conversation, an issue, a ticket, an idea, a note, a bug report,
  or an earlier spec to revise.
- Keep the user's wording for the problem, the intended result, exclusions, and
  decisions they already made; those count as decided by the user.
- Ask only if the subject is absent or could mean materially different changes.

## Method

1. **Ground.**
   - Read enough of the current system to state the problem as concrete
     observations and to make the approach and decisions true of the code as it
     is. Record the locators a builder will need in `Context`.
   - Write `Problem` and `Goal`, listing in `Goal` the needs the design must
     meet, such as fault tolerance, performance, compatibility, or
     maintainability, each with its evidence: a failure that occurs here and
     what it costs, a real data size, a change with evidence behind it such as a
     roadmap item, or the user's statement.
   - Leave out a need without evidence; a guessed need justifies mechanism
     nothing requires.
2. **Design.**
   - Draft your own `Approach`.
   - When this session may delegate, also dispatch one fresh read-only designer,
     briefed with `Problem`, `Goal`, the user's decisions as fixed constraints,
     and the sources, but not your `Approach` or this conversation's reasoning,
     since a search shown the draft anchors on it. It makes no edits, VCS
     mutations, user-owned decisions, or further delegation, and treats the
     brief's claims as claims to check. It reports the design with the least
     mechanism that meets every need, each piece with the need it serves, and,
     each with a concrete scenario and evidence, any false premise and any
     existing consumer a change here would break.
   - Weigh its design against yours piece by piece, merging where useful, and
     keep a piece only where it serves a need the simpler option fails.
   - Ask the user, with a recommendation, when the simpler design meets the
     needs only by dropping a need with weak evidence, or neither design has
     clearly less mechanism.
   - When the designer cannot be dispatched, test each of your pieces against
     doing nothing, doing less, and reusing what exists, and say when presenting
     the `Approach` that no independent designer checked it.
   - Run this step again only if the user redirects the approach.
3. **Agree the approach.**
   - Save as the Save step describes, then present `Problem`, `Goal`, and
     `Approach` without criteria or decisions, and wait for the user's agreement
     before drafting the rest: redirecting the design costs least before details
     rest on it.
   - Under a handover, or when the user already fixed the approach, do not wait;
     decide it and list it among the choices you made.
4. **Draft.**
   - Write the remaining sections under Output against the agreed `Approach`.
   - Settle each decision the Depth test keeps: record each one you decide with
     the option it rejected, and keep each one the user owns as an Open question
     until answered. Under a handover, decide the ones it covers.
   - Record a design of yours that lost to the designer's under `Decisions` with
     why.
   - Check the draft for a fix to a symptom instead of the problem and a
     decision that would be expensive if wrong.
5. **Save.**
   - For a new spec, choose a short lowercase kebab-case slug for the outcome
     and run `agent-store new --workspace <workspace-root> specs <slug>`,
     passing the absolute root of the repository the change belongs to. It
     prints a reserved dated spec file's absolute path; write the spec there.
   - When revising a spec, rewrite its file in place.
   - Never track or publish the store.
   - If there is no repository or saving fails, give the full updated spec
     inline and explain why.

## Output

- Write the sections below in this order, leaving out `Decisions`,
  `Out of scope`, `Open questions`, and `Context` when they have nothing to say;
  never write `None` placeholders.
- Keep the whole spec about a screen long for an ordinary change; a spec that
  needs much more is usually several changes, so offer to split it.

```markdown
# <Imperative title naming the outcome>

## Problem

<2–5 sentences: what goes wrong today, who it hurts, and why it matters now.>

## Goal

<1–3 sentences: what is true once this is done.>

- **N1** <A need the design must meet.> (<its evidence>)

## Approach

<Numbered steps walking through the resulting behavior from trigger to outcome,
marking what is added, changed, or removed from today, or a statement that
behavior is unchanged. When existing data or consumers are affected, the
transition that takes them from old to new, such as a migration or deprecation.>

<Whenever the change has pieces, a Mermaid diagram: the resulting flow with
changed parts marked in their labels, such as `A["parser (new)"]`, since text
rendering drops colors, or the structure before and after when behavior stays
the same.>

| Piece   | Change                       | Serves         | Simpler option it beat           |
| ------- | ---------------------------- | -------------- | -------------------------------- |
| <piece> | <added, changed, or removed> | <need or goal> | <option, often leaving it as is> |

<Or, instead of the table: "Changes no pieces.">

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
- State as criteria the assumptions the change's correctness rests on about how
  its environment behaves, such as ordering, timing, repetition, failure
  partway, concurrent versions, or data changing underneath, and what must hold
  when each one breaks.
- When the work lands in several steps that are each usable alone, group the
  criteria under `### <n>. <name>` headings in landing order.
- Number needs `N1`, criteria `AC1`, decisions `D1`, and questions `Q1` across
  the spec.
- Define a term a newcomer would not know where it is first used, and state each
  fact once.

Presenting:

- Link the spec only after saving it. Show it in full on request.
- Lead with the outcome and open questions. List your choices once, one line
  each with the alternative you rejected.
- Open questions block handoff. After saving each answer, show only what
  changed, why and what remains open.
- After a spec without Open questions, offer in one line to `implement` it or
  publish it. Handing a spec to `implement`, saying to build it, or a handover
  accepts it with every listed choice. Do not take a next step unasked.
- Whenever you present a saved spec and `margin` is on `PATH`, add one line
  offering `margin open <path>` to read and comment on it in the browser. When
  the user says they commented there, read `margin prompt <path>` and treat each
  comment as their feedback on the passage it quotes.

## Publishing

- Only when the user asks to publish a spec or for a ticket, render it for
  teammates: drop the need, criterion, decision, and question IDs, `Verify:`
  lines a teammate cannot run, `Context` paths into this repository, and agent
  workflow terms such as skill names or `.agent/` paths.
- Publish through the tracker's tools, the title as the issue title and the rest
  as the description, converted to the tracker's format with the criteria as its
  checklist and a blocked label or state while Open questions remain.
- Put tracker metadata such as priority or assignee in tracker fields, not the
  body.
- Without a tracker tool, return the ticket as one Markdown block.
- When the user asks to split the work, make each landing step a sub-issue
  blocked by the steps before it.
- The saved spec stays the source: when it changes, offer to update the
  published issues.

## Boundaries

- Do not edit any file but the spec, mutate version control, or change external
  systems while writing the spec. Building it belongs to `implement`.
- Do not expand the change to fill the template, or turn the builder's calls
  into user decisions.
- Never decide a user-owned question the user has not handed you.
