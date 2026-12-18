"""Active documents in one user's Margin server."""

from __future__ import annotations

import secrets
import threading
from dataclasses import dataclass
from typing import TYPE_CHECKING
from urllib.parse import quote

from margin.comments import CommentStore
from margin.render import document_heading
from margin.repository import repository_root

if TYPE_CHECKING:
    from pathlib import Path


@dataclass(frozen=True)
class Registration:
    """A document link grants access under its own root for this registration."""

    path: Path
    root: Path
    token: str
    comments: CommentStore

    def title(self) -> str:
        """Read the current heading, falling back to the filename for missing files."""
        try:
            if (
                self.path.suffix == ".md"
                and self.path.is_file()
                and self.path.resolve() == self.path
            ):
                heading = document_heading(
                    self.path.read_text(errors="replace", encoding="utf-8")
                )
                if heading is not None and heading.strip() != "":
                    return heading
        except OSError:
            # Unreadable reports must still be listed so they can be dismissed.
            pass
        return self.path.name

    def url(self, origin: str = "") -> str:
        """Keep relative paths intact for links and attachments."""
        relative = self.path.relative_to(self.root).as_posix()
        return f"{origin}/{self.token}/{quote(relative)}"


class Registry:
    """Keep one live link per absolute, resolved file path."""

    def __init__(self) -> None:
        self._paths: dict[Path, Registration] = {}
        self._tokens: dict[str, Registration] = {}
        self._lock = threading.Lock()

    def register(self, path: Path) -> Registration:
        """Reuse the current link, or allocate a fresh one for a new registration."""
        with self._lock:
            existing = self._paths.get(path)
            if existing is not None:
                return existing
            repository = repository_root(path)
            entry = Registration(
                path=path,
                root=repository if repository is not None else path.parent,
                token=secrets.token_urlsafe(24),
                comments=CommentStore(path),
            )
            self._paths[path] = entry
            self._tokens[entry.token] = entry
            return entry

    def lookup(self, token: str) -> Registration | None:
        """Return only the registration that issued this URL."""
        with self._lock:
            return self._tokens.get(token)

    def entries(self) -> list[Registration]:
        """Snapshot reports newest first without locking during rendering."""
        with self._lock:
            return list(reversed(self._paths.values()))

    def close(self, path: Path) -> bool:
        """Retire only the specified registration, even if its file is gone."""
        with self._lock:
            # A listed path may since have been replaced by a symlink to
            # another active report. Prefer the original registration.
            if path not in self._paths:
                path = path.resolve()
            entry = self._paths.pop(path, None)
            if entry is None:
                return False
            del self._tokens[entry.token]
            return True

    def dismiss(self, token: str) -> None:
        """Ignore stale browser rows, including ones for a re-registered path."""
        with self._lock:
            entry = self._tokens.pop(token, None)
            if entry is not None:
                del self._paths[entry.path]

    def __len__(self) -> int:
        with self._lock:
            return len(self._paths)
