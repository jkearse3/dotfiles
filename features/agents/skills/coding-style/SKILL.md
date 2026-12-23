---
name: coding-style
description: >-
  Shapes source code so search-driven agents and humans can find, understand,
  change, and verify it: naming, symbol contracts, types that reject invalid
  states, durable checks, and layout, applied in proportion to the change. Use
  whenever writing, editing, generating, or refactoring source code. Not for
  mapping or auditing an existing domain model (use domain-model).
---

# Coding Style

Write code a reader can reach from task language in a few searches, understand
at each definition, and trust its types and checks to reject unsupported states.

- Scale effort to the change: a local edit may need only consistent vocabulary,
  clear types, and coherent layout; public interfaces and structural refactors
  warrant every section. Write Durable Checks applies at any size.
- Apply these rules in full to new or substantially rewritten code, otherwise
  only to code the change introduces or reworks. Never move, reformat, or rework
  untouched code just to conform.

## Names

- Before naming or moving a concept, search the whole repository (schema,
  interfaces, code, tests, docs, user-facing text) for its existing terms, and
  use them. Where usages conflict, follow the durable one and report the
  conflict.
- State the concept in one sentence first; if it needs "and" or hedges, it is
  two concepts or not yet understood.
- Name what a value means to its consumers, not how it is computed: `expiresAt`,
  not `createdPlusTtl`.
- Encode what the type does not: units (`timeoutMs`), instant versus calendar
  date, and booleans as predicates (`isArchived`).
- Qualify generic nouns (`data`, `status`, `type`, `manager`, `util`) with the
  domain question they answer: `approvalStatus`.
- Prefer the shortest name whose search results are mostly relevant; public
  names need more context than locals.
- Use one spelling per concept, so one search finds its behavior, checks, and
  references; no aliases unless an external interface requires them.
- Name modules and files after the behavior or domain question they answer.
- Before finishing, rename anything the change introduced that describes an
  earlier understanding of its behavior.

### Durable Names

Schema names and enum values, serialized and API fields, event, metric, and log
keys, configuration keys, CLI flags, and exported symbols are expensive to
rename once shipped. Before writing one:

1. Define it in one sentence, including what null, empty, or default mean.
2. Compare at least two alternatives against every consumer: schema, code, API,
   and UI.
3. Keep it parallel with its sibling names, states, and cardinality.
4. Settle it in the spec the user agrees. Ask when the repository does not
   decide the term; a durable name the spec does not cover is a deviation to
   present, not a choice to make alone.

### Searchability

- Split a module when unrelated concepts in it keep misleading searches; never
  fragment cohesive code into tiny files.
- Keep orchestrators readable as a sequence of calls named after what they do.
- Keep error codes, event names, configuration keys, and protocol values
  searchable as literals when operations depend on looking them up.
- Give errors enough stable context to lead back to their source.
- Document intentional non-behavior where a maintainer would search for an
  implementation that does not exist.

## Minimal Change

- Search for an existing helper, type, or utility, including one written earlier
  in the change, and extend it when that stays coherent.
- Add only the parameters, branches, configuration, and state the requested
  behavior needs; no hooks for hypothetical callers.

## Symbol Contracts

- Document each public symbol the change introduces or materially changes, and
  each conceptually important internal one, at its definition, in the language's
  doc convention.
- Describe what callers rely on: input and output meaning, units, ordering, side
  effects, failure behavior, empty or default behavior, concurrency, and
  security boundaries. Never restate the name or signature.
- Write any other comment only for a why or constraint the code cannot show, in
  the fewest words that state it.

## Invalid States

Enforce each invariant with the strongest mechanism the language and repository
already provide, in this order:

1. Types that cannot represent the invalid state: tagged unions over
   combinations of nullable fields, required over always-set optional fields,
   distinct ID types where mixing them is a real risk, and exhaustive matching.
2. Parse runtime data once where it enters, returning a type only the parser can
   create: `parseEmail(raw) -> Email`, not `assertValidEmail(raw)` in every
   consumer.
3. A layer every writer passes through, such as data-store constraints or
   schemas; invariants across records or concurrent writers, such as uniqueness,
   belong there even when a parser also checks them.
4. A runtime assertion, only when 1 to 3 cannot express the invariant or would
   cost more than the defect it prevents, in the boundary that owns it, with an
   error named after the invariant.

- An `assert` or `must` helper in production code usually means a type still
  admits an unsupported state; revisit 1 to 3 first.
- Skip type machinery whose reading cost exceeds the risk it removes.

## Failure

- Fix defects at the root cause on every path they reach; never mask the
  symptom.
- Handle or propagate every error with context; never swallow one. Release
  resources on every path.
- Make a mutation complete or leave state recoverable where a partial result
  would matter.
- Escape or parameterize untrusted input before commands, queries, paths, or
  markup; keep secrets out of logs, errors, and output.

## Write Durable Checks

- Add a check when the change alters behavior whose failure would matter to a
  caller, an external system, or persisted state, and nothing already protects
  it. Judge the need by repository examples of similar risk.
- Use the repository's existing check mechanism.
- Confirm each check fails when its behavior breaks. Tautologies do not count:
  restating a type or schema guarantee, asserting a mock returns its configured
  value, deriving the expected value from the code under test, or unreviewed
  snapshots.
- Mocks count only for behavior the code owns, such as request construction or
  error handling, never as evidence of compatibility with what they imitate.
- Run checks only against fixtures, temporary or disposable state, or sandboxes;
  never against production, shared, or the user's real data.
- When a representative check is impractical, add the strongest safe partial one
  and report the gap.

## Cost

- Where input size or I/O count is unbounded, avoid quadratic work, I/O in
  loops, and N+1 queries.
- Elsewhere, prefer clarity and optimize only on measured evidence.

## Layout

Formatters, language rules, and established repository conventions win where
they decide layout.

- Lead each region of a file with its primary concept, public or private, and
  put its supporting declarations directly beneath it; never group by visibility
  alone. Where the language allows, order for the reader rather than by
  dependency.
- In an existing file, insert new declarations as a group at the most sensible
  point rather than reordering around them.
- Write each step of a function as one paragraph, separated by single blank
  lines, so that the first line of each tells a reader what the function does.
- Keep in one paragraph an operation, its error handling, and any check of its
  result; one-line statements that do one job; a declaration and the statements
  that build its value; and a comment and the code it explains. The next
  operation starts a new paragraph:

  ```go
  x := "thing"

  y, err := do(x)
  if err != nil {
  	return err
  }

  print(y)
  ```

- Make a function's final return its own paragraph, unless the function is only
  a few plain lines without a branch or loop.
- When a function has too many steps to scan, move groups of them into named
  functions.
- Never add a blank line after every statement, or several in a row.
- Write a record or object literal with more than one named field as one field
  per line, recursively; positional arguments and collections are exempt.
