---
name: spec
description: >-
  Surfaces consequential design choices for agreement before building, saves the
  spec as Markdown under `.agent/specs/` and publishes a team ticket to a
  tracker on request. Use when the user asks to spec a change, draft or revise a
  spec, ticket, issue or story, or publish one. Not for exploring an idea in
  conversation or building the change (use implement).
---

# Spec

Write a ticket a teammate can pick up. Show the user what the design commits
them to while they can still redirect it. Use an independent designer when
available, then record the agreement and how to tell whether the change works.

## Depth

- A choice is **consequential** if a different answer could reasonably change
  whether the user accepts the result or would be expensive to reverse. Apply
  this test even inside an existing piece. Leave other choices to the builder.
- A **piece** is structure a change adds, changes, or removes that is expensive
  to change once built: a command or package, a process or service, stored state
  or a data format, a public interface or configuration key, a dependency, an
  agent step or subagent, or which module owns a concept.
- Trace a real operation through the affected code and data. Could two builders
  satisfy the request yet disagree on what can happen, who enforces it or what
  changing it later would cost? Follow the difference to a caller, stored record
  or responsibility. For example, a unique key can decide whether rejoining a
  team preserves the previous membership.

## Input

- Take the change from the user's request and context, in whatever form it
  arrives: the conversation, an issue, a ticket, an idea, a note, a bug report,
  or an earlier spec to revise.
- Keep the user's wording for the problem, the intended result, exclusions, and
  decisions they already made; those count as decided by the user.
- Clarify the subject only if absent or ambiguous enough to change the work.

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
   - Draft your own `Approach`. Use Depth to find consequential choices.
   - When this session may delegate, also dispatch one fresh read-only designer,
     briefed with `Problem`, `Goal`, the user's decisions as fixed constraints,
     and the sources, but not your `Approach` or this conversation's reasoning,
     since a search shown the draft anchors on it. It makes no edits, VCS
     mutations, user-owned decisions, or further delegation, and treats the
     brief's claims as claims to check. Give it the same Depth test. Have it
     report the simplest design meeting every need, the need each piece serves
     and a concrete scenario with evidence for each consequential choice, false
     premise or broken consumer it finds.
   - Check its claims. Compare choices even where both designs use the same
     pieces. Keep a piece only where it serves a need a simpler option fails.
   - When the designer cannot be dispatched, test each of your pieces against
     doing nothing, doing less, and reusing what exists, and say when presenting
     the `Approach` that no independent designer checked it.
   - Run this step again only if the user redirects the approach.
3. **Agree the approach.**
   - Keep the user's decisions fixed. Decide the choices a handover covers.
   - For remaining choices, ask directly if the answer depends on a priority the
     user hasn't set or the recommendation sacrifices a stated need. Group
     independent questions so the user can answer each separately. Propose the
     rest together as part of the approach.
   - Save the first draft with `Problem`, `Goal`, `Approach`, settled
     `Decisions` and any `Open questions`. Present it in chat before drafting
     criteria. Show what each consequential choice allows, rules out or makes
     costly, even if settled or delegated. Compare viable alternatives in the
     same situation and explain the cost of each recommendation.
   - Wait for agreement on what the user hasn't settled or delegated. A general
     “looks good” accepts the proposals shown. Open questions still need answers
     or delegation.
   - As each question or proposal is settled, record the choice in `Decisions`
     and retire the question. Keep your choices attributed to you, including
     those made under a handover.
4. **Draft.**
   - Complete the spec against the agreed approach. Turn observable consequences
     into acceptance criteria. Check that these address the problem at its
     source.
   - If drafting reveals another consequential choice, return to agreement for
     that choice and its effects alone.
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

<Show the behavior from trigger to outcome or say what stays the same. Explain
how existing data and consumers make the transition. For each piece added,
changed or removed, show which need it serves and why a simpler option falls
short. Use whichever makes the change easiest to judge, such as a worked
example, schema fragment, call path, sketch, Mermaid diagram or table. Label
changes in words so they survive plain text.>

## Acceptance criteria

- [ ] **AC1** <Behavior that must hold, as "<after>, instead of <before>" for a
      change.>
  - Verify: <how a person or command observes it.>

## Decisions

- **D1** <Who chose what and why, including any viable alternative rejected.>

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
- Lead with the outcome and open questions.
- Open questions block handoff. After saving each answer, show only what
  changed, why and what remains open.
- Once the spec is complete and agreed, offer in one line to `implement` it or
  publish it. Do not take a next step unasked.
- Whenever you present a saved spec and `margin` is on `PATH`, add one line
  offering `margin open <path>` to read and comment on it in the browser. When
  the user says they commented there, read `margin prompt <path>` and treat each
  comment as their feedback on the passage it quotes.

## Publishing

### Write the ticket

- When the user asks for a ticket or to publish a spec, write for an engineer
  with only the ticket and the repository. Lead with the problem and its impact.
- Fit the structure to the work. A bug may need only a reproduction, expected
  behavior and acceptance criteria. A migration may need a schema sketch and an
  explanation of how existing data and callers move over.
- Explain consequential decisions alongside the parts of the solution they
  affect. Keep their implications and the rationale a teammate needs to avoid
  undoing them. Keep every open question distinct from settled decisions.
- Make each acceptance criterion observable and understandable on its own.
  Include repository-relative paths and runnable checks only where useful.
- Omit the discussion history, who chose what, repetition, internal spec IDs,
  machine-local paths and workflow details such as skill names or `.agent/`.
- Compare the ticket with the spec. Preserve every requirement, constraint and
  exclusion without adding commitments or weakening guarantees.

### Deliver the ticket

- For a draft or when no tracker tool is available, return the ticket as one
  Markdown block.
- On request, publish through the tracker's tools. Use the ticket title and
  convert the body to the tracker's format with the criteria as a checklist.
  Mark the issue blocked while open questions remain.
- Put tracker metadata such as priority or assignee in tracker fields, not the
  body.
- When the user asks to split the work, make each landing step a sub-issue
  blocked by the steps before it.
- Keep the saved spec as the source. When it changes, offer to update the
  published issues.

## Boundaries

- Do not edit any file but the spec, mutate version control, or change external
  systems while writing the spec. Building it belongs to `implement`.
- Do not expand the change to fill the template, or turn the builder's calls
  into user decisions.
- Never decide a user-owned question the user has not handed you.
