# Team tickets

Write for an engineer with only the ticket and the repository.

- Use only the six section headings below, in order. Always include the first
  three. Include each remaining section only when it applies. Omit empty
  sections and placeholders.
- Keep the same format across work types. Vary the detail to fit the change.

```markdown
# <Imperative title in sentence case naming the outcome>

## Background

<What happens today, who it affects and why it matters.>

## Goal

<What this work should achieve and why it helps.>

## Acceptance criteria

- [ ] <One independently verifiable outcome.>

## Technical notes

<Agreed design, constraints and consequential decisions. Explain their effects
and the rationale a teammate needs to avoid undoing them.>

## Out of scope

- <Explicit exclusion.>

## Open questions

- <Unresolved decision blocking the work and any recommendation.>
```

## Write the criteria

- Make each checkbox understandable on its own. Include the starting condition
  and action when they change the expected result.
- Choose what to check based on the work. Combine these when needed.

  | Work                 | What establishes completion                                                        |
  | -------------------- | ---------------------------------------------------------------------------------- |
  | Feature              | What someone can do and which limits still apply                                   |
  | Bug                  | The result when repeating the steps in Background                                  |
  | Refactor             | A demonstrable structural improvement and the behavior preserved                   |
  | Documentation        | What a reader can do or determine using the docs                                   |
  | Spike                | Evidence gathered, conclusions, remaining uncertainty and the decision they inform |
  | Performance          | Measured improvement under stated conditions, using only agreed targets            |
  | Migration            | What carries over and which consumers remain compatible                            |
  | Maintenance or chore | The risk resolved or concrete state achieved                                       |

- For a bug, include the known steps to reproduce it in Background.
- Put a spike's research question in Goal. Only questions that prevent the
  investigation from starting belong in Open questions. The investigation can
  succeed even if the proposed solution proves unsuitable.

## Check the ticket

- Include repository-relative paths and runnable checks only where useful.
- Omit the discussion history, who chose what, repetition, internal spec IDs,
  machine-local paths and workflow details such as skill names or `.agent/`.
- Compare the ticket or set of split tickets with the spec. Preserve every
  requirement, constraint, exclusion and unresolved decision without adding
  commitments or weakening guarantees.
