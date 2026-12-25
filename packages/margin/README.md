# margin

`margin` shows a Markdown file as a page in the browser, with its diagrams and
the files beside it. The reader can select a passage and comment on it, and
`margin prompt` prints the comments as a message for a coding agent.

```console
$ margin serve docs/plan.md
http://localhost:61008/UQ2Y…/docs/plan.md
$ margin prompt docs/plan.md
Review comments on `/home/me/project/docs/plan.md`, each quoting the passage it is about:

1. Line 12:
   > the passage
   What about the other case?
```

`margin open` also opens the page, or without a file the list of active
documents. `margin list` shows them in the terminal, `margin close` retires
their links, and `margin stop` stops the server.

## The server

One server for each user serves all documents. The first command that needs it
starts it in the background, and it runs until `margin stop`.

- It listens on `127.0.0.1`. A document's URL holds a secret token, which gives
  access to every file in the document's repository, or in its folder outside of
  one, and to no other file.
- Its folder is `$XDG_STATE_HOME/margin/run`. Commands talk to it through
  `server.sock`; `internal/server/protocol.go` describes the messages. It keeps
  `server.lock` locked while it runs, so there is never a second one.
- Raw HTML in a document shows as text. Other files show as they are, and the
  browser runs no script in them.

A new version of `margin` works with a server that an older version started, but
only `margin stop --force` and the next `margin open` replace that server. The
documents then need new links.

## Comment files

Comments are kept in one JSON file for each document:

- in a repository, in the ignored `.agent/margin/` of the main checkout, which
  all worktrees and workspaces share, at the document's path in the repository
  plus `.json`;
- elsewhere, in `$XDG_STATE_HOME/margin/`, at the document's absolute path plus
  `.json`.

```json
{
  "version": 1,
  "document": "docs/plan.md",
  "comments": [
    {
      "id": "3f9c0a1b2d4e",
      "created": "2026-12-08T09:30:00+00:00",
      "quote": "the passage the comment is about",
      "prefix": "text just before it",
      "suffix": "text just after it",
      "line_hint": 12,
      "body": "the comment",
      "status": "open"
    }
  ]
}
```

`quote`, `prefix`, and `suffix` are text of the page, not of the Markdown
source. The last two hold up to 32 characters, and `line_hint` is the line of
the source on which the passage's block started, or null. With them the page and
`margin prompt` find the passage again after the document has changed. White
space may differ. `status` is `open` or `resolved`.

## Development

`margin` is a Go CLI; see "Go CLIs" in the repository's `AGENTS.md`. `main.go`
runs the commands in `internal/command`. They ask the server in
`internal/server`, except that `prompt` reads the comments on a file itself. The
server shows the documents of `internal/document`, which `internal/markdown`
renders with the pages and scripts in `internal/assets`, and their comments,
which `internal/comment` keeps. The build runs the tests too:

```console
$ go test ./packages/margin/...
$ nix build .#margin
```

`go test` needs `git`, `node`, and `agent-store` on `PATH`.
