"""The registry: the jj repositories whose worktrees worktrees manages.

The registry is the plain text file ``$XDG_CONFIG_HOME/worktrees/repositories``,
``~/.config`` standing in for an unset or relative ``$XDG_CONFIG_HOME``. Each
line holds one repository's main checkout path, with a leading ``~`` for the
home directory; blank lines and lines starting with ``#`` are skipped. A
missing file registers nothing. ``worktrees repo add`` and ``worktrees repo
remove`` edit it, keeping every other line, and it can be edited by hand.
"""

from __future__ import annotations

import os
import tempfile
from pathlib import Path

from worktrees.worktree import WorktreeError, display_path, is_same_folder

_HEADER = (
    "# Repositories whose worktrees worktrees manages, one main checkout per line.\n"
    + "# Edit with worktrees repo add and worktrees repo remove, or by hand.\n"
)


def registry_path() -> Path:
    """Return the registry file's path, whether or not it exists."""
    config_home = os.environ.get("XDG_CONFIG_HOME", "")
    base = Path(config_home) if os.path.isabs(config_home) else Path.home() / ".config"
    return base / "worktrees" / "repositories"


def registered_repositories() -> list[Path]:
    """Return every registered main checkout path, with ``~`` expanded, in file order, each once.

    Paths are returned as written, so one that no longer exists is still
    returned. Raises WorktreeError when the registry exists but cannot be read.
    """
    repositories: list[Path] = []
    for line in _read_lines():
        path = _entry_path(line)
        if path is not None and not any(is_same_folder(path, seen) for seen in repositories):
            repositories.append(path)
    return repositories


def is_registered(checkout: Path) -> bool:
    """Return whether the main checkout CHECKOUT is registered."""
    return any(is_same_folder(checkout, path) for path in registered_repositories())


def register(checkout: Path) -> bool:
    """Add the main checkout CHECKOUT to the registry, creating the file when missing.

    Returns False, changing nothing, when it is already registered. The line
    written spells a path inside the home directory with ``~``. Raises
    WorktreeError when the registry cannot be read or written.
    """
    if is_registered(checkout):
        return False

    lines = _read_lines()
    if not registry_path().exists():
        lines = _HEADER.splitlines()
    _write_lines([*lines, display_path(checkout)])
    return True


def unregister(checkout: Path) -> bool:
    """Remove every registry line naming CHECKOUT, keeping the other lines.

    Returns False, changing nothing, when no line names it. Raises
    WorktreeError when the registry cannot be read or written.
    """
    lines = _read_lines()
    kept = [line for line in lines if not _names(line, checkout)]
    if len(kept) == len(lines):
        return False
    _write_lines(kept)
    return True


def _names(line: str, checkout: Path) -> bool:
    path = _entry_path(line)
    return path is not None and is_same_folder(path, checkout)


def _entry_path(line: str) -> Path | None:
    """Return the path a registry line names, or None for a blank or comment line."""
    entry = line.strip()
    if entry == "" or entry.startswith("#"):
        return None
    return Path(entry).expanduser()


def _read_lines() -> list[str]:
    try:
        return registry_path().read_text().splitlines()
    except FileNotFoundError:
        return []
    except OSError as error:
        raise WorktreeError(f"could not read the registry {registry_path()}: {error}") from error


def _write_lines(lines: list[str]) -> None:
    """Replace the registry with LINES at once, so a failure never leaves it half written."""
    # The registry may be a symlink, such as one a home manager placed, so the file it points to is replaced.
    path = Path(os.path.realpath(registry_path()))
    temporary: Path | None = None
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile("w", dir=path.parent, prefix=".repositories-", delete=False) as file:
            temporary = Path(file.name)
            _ = file.write("".join(f"{line}\n" for line in lines))
        os.replace(temporary, path)
    except OSError as error:
        if temporary is not None:
            temporary.unlink(missing_ok=True)
        raise WorktreeError(f"could not write the registry {registry_path()}: {error}") from error
