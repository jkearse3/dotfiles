"""Comments on documents, kept as one JSON file per document.

Inside a repository the files live in its ignored ``.agent/margin/`` store,
which every jj workspace and Git worktree of the repository shares, at the
document's repository-relative path plus ``.json``. Outside any repository they
live under ``$XDG_STATE_HOME/margin/`` at the document's absolute path plus
``.json``. Each file reads, without margin, as::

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

``quote`` is the commented text as the rendered page shows it; ``prefix`` and
``suffix`` hold up to 32 characters around it, and ``line_hint`` the source
line of the block it started in, so the page can find the passage again after
the document is rewritten. ``status`` is ``open`` or ``resolved``.
"""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
import threading
import uuid
from dataclasses import asdict, dataclass, replace
from datetime import UTC, datetime
from pathlib import Path
from typing import Literal, cast

from margin.repository import repository_root

FORMAT_VERSION = 1
STORE_NAME = "margin"
# Multiple registrations (including linked worktrees) can share a comment
# file. Serialize the read-modify-write operation across the whole process.
_WRITE_LOCK = threading.Lock()

type CommentStatus = Literal["open", "resolved"]
COMMENT_STATUSES: tuple[CommentStatus, ...] = ("open", "resolved")


class CommentError(Exception):
    """A comment file or request margin cannot use, with a message for people."""


@dataclass(frozen=True)
class CommentDraft:
    """A new comment as the page submits it."""

    quote: str
    prefix: str
    suffix: str
    line_hint: int | None
    body: str


@dataclass(frozen=True)
class Comment:
    """One stored comment; see the module docstring for each field."""

    id: str
    created: str
    quote: str
    prefix: str
    suffix: str
    line_hint: int | None
    body: str
    status: CommentStatus


class CommentStore:
    """Reads and writes the comment files of documents under one root.

    Writes replace the whole file atomically and are serialized, so concurrent
    requests never lose a comment. A file margin cannot parse is never
    overwritten: reading or changing it raises CommentError.
    """

    def __init__(self, document: Path) -> None:
        """Hold the store for DOCUMENT and every document beside it.

        Nothing runs until the first comment is read or written, so a store
        that cannot be located fails those requests rather than margin itself.
        Inside a repository the store directory is created on the first write.
        """
        self._repository = repository_root(document)
        self._key_root = Path("/") if self._repository is None else self._repository
        self._located_directory: Path | None = None
        self._is_prepared = False

    def comments(self, document: Path) -> list[Comment]:
        """Return DOCUMENT's comments in creation order; none if it has no file."""
        return self._read(document)

    def add(self, document: Path, draft: CommentDraft) -> Comment:
        """Store DRAFT as a new open comment on DOCUMENT and return it."""
        comment = Comment(
            id=uuid.uuid4().hex[:12],
            created=datetime.now(UTC).isoformat(timespec="seconds"),
            quote=draft.quote,
            prefix=draft.prefix,
            suffix=draft.suffix,
            line_hint=draft.line_hint,
            body=draft.body,
            status="open",
        )
        with _WRITE_LOCK:
            self._write(document, [*self._read(document), comment])
        return comment

    def set_status(
        self, document: Path, comment_id: str, status: CommentStatus
    ) -> Comment:
        """Set the status of DOCUMENT's comment COMMENT_ID and return it."""
        with _WRITE_LOCK:
            comments = self._read(document)
            index = _index_of(comments, comment_id)
            changed = replace(comments[index], status=status)
            comments[index] = changed
            self._write(document, comments)
        return changed

    def delete(self, document: Path, comment_id: str) -> None:
        """Remove DOCUMENT's comment COMMENT_ID."""
        with _WRITE_LOCK:
            comments = self._read(document)
            del comments[_index_of(comments, comment_id)]
            self._write(document, comments)

    def _file(self, document: Path) -> Path:
        relative = document.resolve().relative_to(self._key_root)
        return self._directory() / f"{relative.as_posix()}.json"

    def _directory(self) -> Path:
        if self._located_directory is None:
            if self._repository is None:
                self._located_directory = _state_home() / STORE_NAME
            else:
                # The shared main checkout, found without creating anything.
                main_checkout = _agent_store(
                    "root", "--workspace", str(self._repository)
                )
                self._located_directory = Path(main_checkout) / ".agent" / STORE_NAME
        return self._located_directory

    def _document_name(self, document: Path) -> str:
        resolved = document.resolve()
        if self._repository is None:
            return str(resolved)
        return resolved.relative_to(self._repository).as_posix()

    def _read(self, document: Path) -> list[Comment]:
        file = self._file(document)
        try:
            text = file.read_text(encoding="utf-8")
        except FileNotFoundError:
            return []
        except OSError as error:
            raise CommentError(f"cannot read {file}: {error}") from error
        return _parse_comment_file(text, file)

    def _write(self, document: Path, comments: list[Comment]) -> None:
        if not self._is_prepared and self._repository is not None:
            # Creates the store and keeps it ignored, as for every .agent store.
            _ = _agent_store("dir", "--workspace", str(self._repository), STORE_NAME)
        self._is_prepared = True

        file = self._file(document)
        file.parent.mkdir(parents=True, exist_ok=True)
        content = {
            "version": FORMAT_VERSION,
            "document": self._document_name(document),
            "comments": [asdict(comment) for comment in comments],
        }
        with tempfile.NamedTemporaryFile(
            "w", encoding="utf-8", dir=file.parent, delete=False, suffix=".tmp"
        ) as temporary:
            try:
                json.dump(content, temporary, indent=2, ensure_ascii=False)
                _ = temporary.write("\n")
            except BaseException:
                os.unlink(temporary.name)
                raise
        os.replace(temporary.name, file)


def parse_comment_draft(raw: object) -> CommentDraft:
    """Return the draft a page request's JSON object RAW describes.

    Raises CommentError when a field is missing or has the wrong type, or when
    the quote or body is blank.
    """
    fields = _object(raw, "comment")
    draft = CommentDraft(
        quote=_string(fields, "quote"),
        prefix=_string(fields, "prefix"),
        suffix=_string(fields, "suffix"),
        line_hint=_optional_int(fields, "line_hint"),
        body=_string(fields, "body"),
    )
    if draft.quote.strip() == "" or draft.body.strip() == "":
        raise CommentError("a comment needs a quoted passage and a body")
    return draft


def parse_comment_status(raw: object) -> CommentStatus:
    """Return RAW as a comment status, or raise CommentError."""
    for status in COMMENT_STATUSES:
        if raw == status:
            return status
    raise CommentError(f"status must be one of {', '.join(COMMENT_STATUSES)}")


def _parse_comment_file(text: str, file: Path) -> list[Comment]:
    try:
        content = _object(json.loads(text), str(file))
        version = content.get("version")
        if version != FORMAT_VERSION:
            raise CommentError(f"version {version!r} is not {FORMAT_VERSION}")
        entries = content.get("comments")
        if not isinstance(entries, list):
            raise CommentError("comments is not a list")
        return [_parse_comment(entry) for entry in cast(list[object], entries)]
    except (json.JSONDecodeError, CommentError) as error:
        raise CommentError(f"{file} is not a margin comment file: {error}") from error


def _parse_comment(raw: object) -> Comment:
    fields = _object(raw, "comment")
    return Comment(
        id=_string(fields, "id"),
        created=_string(fields, "created"),
        quote=_string(fields, "quote"),
        prefix=_string(fields, "prefix"),
        suffix=_string(fields, "suffix"),
        line_hint=_optional_int(fields, "line_hint"),
        body=_string(fields, "body"),
        status=parse_comment_status(fields.get("status")),
    )


def _object(raw: object, what: str) -> dict[str, object]:
    if not isinstance(raw, dict):
        raise CommentError(f"{what} is not a JSON object")
    return cast(dict[str, object], raw)


def _string(fields: dict[str, object], name: str) -> str:
    value = fields.get(name)
    if not isinstance(value, str):
        raise CommentError(f"{name} is not a string")
    return value


def _optional_int(fields: dict[str, object], name: str) -> int | None:
    value = fields.get(name)
    if value is None:
        return None
    if isinstance(value, bool) or not isinstance(value, int):
        raise CommentError(f"{name} is not a whole number")
    return value


def _index_of(comments: list[Comment], comment_id: str) -> int:
    for index, comment in enumerate(comments):
        if comment.id == comment_id:
            return index
    raise CommentError(f"no comment {comment_id}")


def _state_home() -> Path:
    configured = os.environ.get("XDG_STATE_HOME")
    if configured is None or configured == "":
        return Path.home() / ".local" / "state"
    return Path(configured)


def _agent_store(*arguments: str) -> str:
    try:
        completed = subprocess.run(
            ["agent-store", *arguments],
            capture_output=True,
            text=True,
            check=False,
        )
    except OSError as error:
        raise CommentError(f"cannot run agent-store: {error}") from error
    if completed.returncode != 0:
        detail = completed.stderr.strip()
        raise CommentError(f"agent-store {arguments[0]} failed: {detail}")
    return completed.stdout.strip()
