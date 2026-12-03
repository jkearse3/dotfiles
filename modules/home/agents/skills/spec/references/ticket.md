# Ticket Format

A ticket is the spec rendered for the people who pick up the work: a teammate
reads what is wrong, why it matters, and what is decided in under a minute, and
an agent holding only the ticket has every fact it needs to start building.
Render the ticket from the spec alone. It rearranges and condenses the spec's
content, and states nothing the spec does not.

## Mapping

Write the ticket's sections in this order, and leave out any section with
nothing to say; never write `None` placeholders.

```markdown
# <Spec title>

## Problem

<What goes wrong today, from the spec's Problem.>

## Why it matters

<Who it hurts, what it costs or blocks, and why now, from the spec's Problem.>

## Solution

<The spec's Goal.>

<One short paragraph on the approach, summarized from the acceptance criteria.>

**Key decisions**

- <Decision>, because <reason>.

## Acceptance criteria

### <Milestone name>

- [ ] <Criterion headline>
  - <Detail>

## Out of scope

- <What must not be built or changed.>

## Implementation notes

- <How the work must be built>, because <reason>.
- `<locator>`: <what it shows or the pattern to follow>.

## How to verify

- <Check, and what is observed.>

## Context

- <Evidence or link, and what it provides.>

## Open questions

- <Question>. Options: <each, and what it leads to>. Recommended: <option>,
  because <reason>.
```

- **Problem** and **Why it matters** split the spec's Problem: what goes wrong
  in the first, who it hurts, what it costs, and why now in the second. When the
  spec's Problem gives no reason the work matters, leave the section out and say
  so after the ticket instead of inventing one.
- **Solution** opens with the Goal. The approach paragraph is the level of
  detail a reviewer would agree or disagree with, not a step list. Each `Why:`
  line becomes a Key decision.
- **Acceptance criteria** keep each criterion's headline as a checklist item and
  its details, including code blocks, under it. Drop criterion and question IDs,
  the milestone outline, and the `Delivers:` and `Needs:` lines. Use milestone
  headings only when there are several.
- **Out of scope** holds the Boundaries lines about what must not be built or
  changed. **Implementation notes** hold the Boundaries lines about how the work
  must be built, with their `Why:` as the reason, and the code locators from
  Context.
- **How to verify** holds every `Verify:` line, from criteria and Boundaries
  alike, as a plain check that names what it proves.
- **Context** holds the rest of the spec's Context: the cause, evidence, and
  links.
- **Open questions** keep their options and recommendation.

## Splitting

When the user asks to split the work, each milestone becomes a sub-issue titled
with its name and holding its criteria with the Key decisions and How to verify
checks that come from them. Each `Needs:` becomes a blocked-by relation on the
milestones it names. The parent issue keeps every other part of the ticket,
since Boundaries and Context hold only what every milestone shares.

## Rules

- Write no agent workflow terms in the ticket, such as skill names, run records,
  or `.agent/` paths; a teammate without those tools must follow it.
- Put no tracker metadata, such as priority, estimate, labels, or assignee, in
  the body; tracker fields carry those.
- Convert the Markdown when the tracker needs another format, keeping the
  checklist as the tracker's checklist.
- Before publishing or returning the ticket, reread it as its assignee with only
  the ticket and its links: they must be able to say what is wrong, why it
  matters, what is decided, what is excluded, and how to know it is done. Fix
  each gap in the rendering; take a gap in the spec itself back to the user as a
  spec revision first.
