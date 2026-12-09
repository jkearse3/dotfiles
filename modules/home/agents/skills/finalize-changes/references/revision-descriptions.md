# Revision Descriptions

## Subject

- Follow the repository's documented format; otherwise Conventional Commits:
  `type(scope): description`.
- Types: `feat`, `fix`, `refactor`, `perf`, `style`, `chore`, `docs`, `test`,
  `ci`, `build`.
- Agent configuration is `feat` when behavior changes, `refactor` when
  reorganized, `docs` only when behavior is unchanged.
- Imperative, lowercase, no period, about 50 characters.
- Mark a user-approved breaking change with `!` and a `BREAKING CHANGE:` footer.

## Body

- Always write one; it says what the subject and diff do not.
- Give why when known; otherwise non-obvious details, compatibility, risks, or
  exclusions.
- Put prior state, the change, and other details in separate paragraphs.
- State context directly; cite an issue or commit only to reinforce it.
- Write for a reader with only the repository: no tool output, no alternatives
  not taken.

## Footer

- Reference a governing issue as `Refs PROJ-123` or `Refs #123`, one per line,
  never `Closes` or `Fixes`; source it from the bookmark, plan, or issue.
- Never add `Co-authored-by` unless the user names a co-author.

## Validate

Format, then validate the exact value you pass to jj:

```bash
desc="$(printf '%s\n' "$desc" | commit-message format)"
printf '%s\n' "$desc" | commit-message validate --require-body --conventional
```

- Drop `--conventional` when the repository defines its own format.
- Add `--require-footer 'Refs PROJ-123'` per required issue footer.
- Revise until it passes.
- Never format a user-supplied message; validate it with plain
  `commit-message validate` and stop if it fails.
