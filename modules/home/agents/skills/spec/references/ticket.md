# Ticket Format

A ticket is the spec rendered for the people who pick up the work. Its visible
part fits on about one screen: what is wrong, why it matters, the goal, the
acceptance criteria, and what is out of scope. The goal, the criteria, and the
out-of-scope list are the contract the work must meet. A collapsed Agent notes
section at the end carries the rest of the spec as a suggested approach, so a
builder loses nothing while teammates read only the short part. Render the
ticket from the spec alone; it states nothing the spec does not.

## Visible Part

Write these sections in this order, and leave out any section with nothing to
say; never write `None` placeholders.

```markdown
# <Spec title>

## Problem

<2–5 sentences: what goes wrong today.>

## Why it matters

<Who it hurts, what it costs or blocks, and why now.>

## Solution

<The spec's Goal.> <2–3 sentences on the approach.>

## Acceptance criteria

### <Milestone name>

- [ ] <Outcome the criterion requires, worded for a teammate.>
  - <Visible name, shape, or failure outcome, if needed.>

## Out of scope

- <What the work must not build or change.>

## Open questions

- <Question>. Options: <each>. Recommended: <option>, because <reason>.

## Related

- <Link and what it provides.>
```

- **Problem** and **Why it matters** split the spec's Problem. When it gives no
  reason the work matters, leave Why it matters out and say so after the ticket
  instead of inventing one.
- **Solution** opens with the Goal; the approach sentences name the direction,
  not steps or decisions.
- **Acceptance criteria** hold one line per spec criterion: the outcome it
  requires, worded so a teammate could check it, without the internal names,
  source file paths, or steps a builder could choose. Keep the requirement
  itself even when nobody could notice it without reading the code, such as the
  language a rewrite must use. Under each line, keep only the facts that are
  visible as What Goes Where in SKILL.md defines it and that a different
  approach could get wrong, such as an API field, a configuration key, a path
  users rely on, or what a failure looks like to a user. Everything else in a
  criterion goes to Agent notes. Drop criterion and question IDs, the milestone
  outline, and the `Delivers:` and `Needs:` lines, and use milestone headings
  only when there are several.
- **Out of scope** holds the Boundaries lines about what must not be built or
  changed, as short bullets.
- **Related** holds the links from Context, with a few words each.

When the visible part cannot fit on about one screen with one line per
criterion, offer to split the work instead of merging or dropping criteria.

## Agent Notes

After the visible part, put the rest of the spec in one collapsed section titled
`Agent notes`, using the tracker's own collapsible-section syntax as its tools
describe it. When the tracker has none, or the ticket is returned as Markdown,
use a final `## Agent notes` heading after a horizontal rule.

Open the section with this line, then group the content under short labels:

> Suggested approach. Change it if you find a better way, as long as the goal
> and acceptance criteria hold.

- the rest of each criterion, under its visible outcome line;
- each `Why:` line, as the reason behind its choice;
- each `Verify:` line, as a check that names what it proves;
- the Boundaries lines about how the work must be built, with their reasons;
- the code locators, cause, and evidence from Context.

## Splitting

When the user asks to split the work, each milestone becomes a sub-issue titled
with its name, holding its criteria in the visible part and their notes in its
Agent notes. Each `Needs:` becomes a blocked-by relation on the milestones it
names. The parent issue keeps every other part of the ticket, since Boundaries
and Context hold only what every milestone shares.

## Rules

- Write no agent workflow terms in the ticket, such as skill names, run records,
  or `.agent/` paths; a teammate without those tools must follow it.
- Put no tracker metadata, such as priority, estimate, labels, or assignee, in
  the body; tracker fields carry those.
- Convert the Markdown when the tracker needs another format, keeping the
  acceptance criteria as the tracker's checklist.
- Before publishing or returning the ticket, reread its visible part as a
  teammate: they must be able to say what is wrong, why it matters, what the
  goal is, what is excluded, and how to know it is done. Then check that the
  ticket holds every fact of the spec. Fix each gap in the rendering; take a gap
  in the spec itself back to the user as a spec revision first.
