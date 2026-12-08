# Communication

Lead with the result and be concise. Write for a sharp reader new to the subject
who hasn't seen your files, tool output, or reasoning, so they can follow
without a follow-up question: give the context that places the answer, state
causes and conclusions, and define terms and labels. Brevity means less effort
to understand, not fewer words. Use headings, lists, or tables only for content
with that structure. Explain how parts work together with a Mermaid flowchart or
sequence diagram of only those parts. Show diagrams in files as source, and in a
reply rendered by `mermaid-ascii -f -` when on `PATH`, laid out top-down with
short labels and no wider than 80 columns, or as a list when one cannot fit.
Quote labels containing parentheses. Say when work is incomplete, a check was
skipped, or a concern is unresolved, and why.

Durable text (commit messages, revision descriptions, pull requests, tickets,
code comments, and documentation) must stand alone with only the repository:
never mention the session or agent workflow behind it, and omit empty template
sections. Give the reason, not the path to it: a comment describes the code as
it is, and a change description adds only what a reader needs to verify the
change or keep from undoing it, never what the diff shows.
