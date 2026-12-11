---
name: notes
description: >-
  Create, find, or read durable local notes the user wants to revisit later:
  architecture docs, decision rationale, findings, and other parked knowledge.
  Use when the user asks to leave or jot a note, drop a doc in the notebook,
  save where work stands to pick it up later, or come back to a prior note. Not
  for capturing something the user did not ask to keep.
---

# Notes

Keep durable, revisitable knowledge in an ignored local notebook. A note is an
ordinary Markdown file under `.agent/notes/`, not execution authority or an
approval record. Notes hold unstructured knowledge worth keeping: architecture
and design write-ups, decision rationale, findings parked for later, and where a
piece of work stands so a later session can pick it up. They carry no schema and
no lifecycle.

## Input

- Create when the user asks to leave, jot, write, or save a note or document.
  Infer the topic from the request and conversation.
- Find or read when the user asks what notes exist, or to open, recall, or come
  back to a prior note.
- An explicit request to show, list, or edit a note authorizes only that
  ordinary file operation.

## Create

1. Choose a concise lowercase kebab-case slug for the topic. Run
   `agent-store new --workspace <target-repo> notes <slug>`, passing the
   absolute path of the repository you are working in as `<target-repo>`; it
   never derives the target from the current working directory, and prints the
   new note's absolute path. If it reports ambiguous storage or a safety
   failure, stop and report that error rather than bypassing it.
2. Write the note to that path using the structure below. Draw on the
   conversation and inspect only a path or claim whose correctness is genuinely
   uncertain; mark other uncertainty explicitly rather than reconstructing the
   repository.
3. Report the absolute path. Do not perform described follow-on work or modify
   revision history.

## Find And Read

- Resolve the store root with `agent-store root --workspace <target-repo>`, as
  Create passes `<target-repo>`. Notes live directly under
  `<root>/.agent/notes/` as dated Markdown files.
- List the store when the user asks what notes exist.
- To open a note, match its dated filename and slug against the request without
  reading every note. Read it when exactly one is clearly intended; otherwise
  list the candidates and ask.
- A note is a snapshot. Before acting on what it says about files, revisions, or
  other repository state, check that state directly and report drift that
  changes the goal or next step. A note never grants authority the user has not
  given.

## Content

- Keep only what makes the note useful when the user returns to it cold, and
  prefer stable paths and symbols over copied content or fragile line numbers.
- The heading and a short orienting line are the only fixed parts; add whatever
  sections the material warrants.
- A note meant for picking work back up states where the work stands, the next
  step, and what was tried and failed, with the evidence.

```markdown
# <Note title>

<One line on what this note is and why it was kept.>

<Body: whatever the note needs — prose, decisions and their rationale, diagrams,
references, open questions. No required sections.>
```

## Boundaries

- Write a note only when the user asks for one, never as a side effect of other
  work; otherwise this skill is read-only.
- Keep `.agent/notes/` entirely ignored and untracked. Never treat it as a task
  registry or add status fields such as completion, ownership, approval, or
  lifecycle state. The only authorized mutations are notes below `.agent/notes/`
  and safe creation of that ignored store.
- Do not edit, move, rename, archive, or delete an existing note unless the user
  asks. Notes are the user's durable record; leave prior notes intact.
- Never include credentials, tokens, private keys, `.env` values, or other
  secrets; name safe retrieval instructions instead.
