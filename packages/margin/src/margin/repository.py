"""Find the jj or Git working copy that holds a document."""

from __future__ import annotations

from pathlib import Path


def repository_root(document: Path) -> Path | None:
    """Return the nearest jj or Git working copy enclosing DOCUMENT, if any.

    A jj workspace has a ``.jj`` directory and a Git worktree a ``.git``
    directory or file at its root. The result is resolved, as is DOCUMENT
    before the search.
    """
    directory = document.resolve().parent
    for candidate in (directory, *directory.parents):
        if (candidate / ".jj").is_dir() or (candidate / ".git").exists():
            return candidate
    return None
