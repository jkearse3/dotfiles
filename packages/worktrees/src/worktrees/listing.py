"""Finding the registered repositories' worktrees and laying them out.

They are laid out as list shows them.
"""

from __future__ import annotations

import shlex
import sys
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

from worktrees.messages import PROGRAM
from worktrees.surfaces import (
    OpenSurface,
    SurfaceDriver,
    surfaces_by_label,
    surfaces_per_app,
)
from worktrees.worktree import (
    Inventory,
    Repository,
    Revision,
    UnreadableRepository,
    UnregisteredRepositoryError,
    Worktree,
    WorktreeError,
    discover_worktrees,
    display_path,
    main_checkout,
    read_status,
    registered_repository_at,
)


def registered_inventory(registered: Sequence[Repository]) -> Inventory:
    """Return the worktrees of the REGISTERED repositories.

    Each repository that cannot be read is warned about on stderr.
    """
    inventory = discover_worktrees(registered)
    for unreadable in inventory.unreadable:
        print(unreadable_warning(unreadable), file=sys.stderr)
    return inventory


def unreadable_warning(unreadable: UnreadableRepository) -> str:
    """Say that UNREADABLE's repository is skipped, and why.

    The message gives the command that unregisters it.
    """
    repository = unreadable.repository
    return (
        f"{PROGRAM}: warning: skipping registered repository {display_path(repository.checkout)}: "
        + f"{unreadable.reason}; unregister it with: worktrees repo remove {shlex.quote(repository.name)}"
    )


def note_if_unregistered(cwd: Path, registered: Sequence[Repository]) -> None:
    """Say on stderr when CWD is in a repository that is not registered.

    That repository's worktrees are then missing from a listing.
    """
    try:
        checkout = main_checkout(cwd)
    except WorktreeError:
        return
    if registered_repository_at(checkout, registered) is None:
        print(f"{PROGRAM}: {UnregisteredRepositoryError(checkout)}", file=sys.stderr)


def worktree_references(cwd: Path, registered: Sequence[Repository]) -> list[str]:
    """Return every WORKTREE argument the commands accept, for shell completion.

    The commands are open, rename, reset, close, and remove. Inside a
    REGISTERED repository, the bare NAMEs of its worktrees come first; every
    registered repository's worktree's ``REPO/NAME`` follows. Each repository
    costs one jj call, and the current directory one more; no worktree's state
    is read and the app is not asked, so this stays fast enough to run on every
    completion request.
    """
    worktrees = registered_inventory(registered).worktrees
    try:
        repository = registered_repository_at(main_checkout(cwd), registered)
    except WorktreeError:
        repository = None
    prefix = None if repository is None else f"{repository.name}/"

    references: list[str] = []
    if prefix is not None:
        for worktree in worktrees:
            name = worktree.label.removeprefix(prefix)
            if name != worktree.label and "/" not in name:
                references.append(name)
    references.extend(worktree.label for worktree in worktrees)
    return references


@dataclass(frozen=True)
class WorktreeRow:
    """One worktree as list shows it."""

    worktree: Worktree
    # free, busy, or error when jj could not read the worktree.
    state: str
    task: str
    error: str | None
    surfaces: tuple[OpenSurface, ...]
    unsaved: tuple[Revision, ...] | None


def collect_rows(
    drivers: Sequence[SurfaceDriver],
    worktrees: Sequence[Worktree],
    *,
    app_errors: dict[str, str] | None = None,
) -> list[WorktreeRow]:
    """Return each of WORKTREES' rows, in order.

    An app that fails leaves its surfaces out, with a warning, rather than
    failing the listing.
    """
    surfaces = surfaces_by_label(drivers, worktrees, errors=app_errors)
    rows: list[WorktreeRow] = []
    for worktree in worktrees:
        try:
            status = read_status(worktree)
        except WorktreeError as error:
            unsaved = None
            state, task, message = "error", "", str(error)
        else:
            unsaved = status.unsaved
            state, task, message = (
                ("free" if status.is_free else "busy"),
                status.task,
                None,
            )
        rows.append(
            WorktreeRow(
                worktree=worktree,
                state=state,
                task=task,
                error=message,
                surfaces=tuple(surfaces.get(worktree.label, [])),
                unsaved=unsaved,
            )
        )
    return rows


def worktree_table(rows: Sequence[WorktreeRow]) -> list[str]:
    """Format ROWS as aligned lines under a header line."""
    cells = [("WORKTREE", "STATE", "OPEN", "TASK")]
    for row in rows:
        apps = [
            driver.app_name if count == 1 else f"{driver.app_name} ({count})"
            for driver, count in surfaces_per_app(row.surfaces)
        ]
        task = row.error if row.error is not None else row.task
        cells.append(
            (
                row.worktree.label,
                row.state,
                ", ".join(apps) if len(apps) > 0 else "-",
                task,
            )
        )
    widths = [max(len(cell[column]) for cell in cells) for column in range(3)]
    return [
        (
            "  ".join(cell.ljust(width) for cell, width in zip(cell_row[:3], widths))
            + "  "
            + cell_row[3]
        ).rstrip()
        for cell_row in cells
    ]
