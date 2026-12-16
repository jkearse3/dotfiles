"""list: every worktree with its state and where it is open, or only their names."""

from __future__ import annotations

import json
import sys
from collections.abc import Sequence
from pathlib import Path

from worktrees.listing import (
    collect_rows,
    note_if_unregistered,
    registered_inventory,
    unreadable_warning,
    worktree_references,
    worktree_table,
)
from worktrees.processes import process_record, processes_by_folder
from worktrees.surfaces import SurfaceDriver
from worktrees.worktree import (
    Repository,
    UnregisteredRepositoryError,
    WorktreeError,
    main_checkout,
    registered_repository_at,
)


def current_repository(cwd: Path, registered: Sequence[Repository]) -> Repository:
    """Resolve the scope before querying any other repository or its worktrees."""
    checkout = main_checkout(cwd)
    repository = registered_repository_at(checkout, registered)
    if repository is None:
        raise UnregisteredRepositoryError(checkout)
    return repository


def list_worktree_references(cwd: Path, registered: Sequence[Repository]) -> None:
    """Print worktree_references' WORKTREE arguments, one per line, for scripts."""
    for reference in worktree_references(cwd, registered):
        print(reference)


def list_worktrees(
    drivers: Sequence[SurfaceDriver],
    cwd: Path,
    registered: Sequence[Repository],
    *,
    as_json: bool,
    current: bool,
) -> None:
    """Print every REGISTERED repository's worktrees as a table, or JSON with AS_JSON.

    The JSON is an array of objects. Each object's ``open`` lists where the
    worktree is open, as the app's key and its ID for the surface; an empty
    list is conclusive only when open_errors is empty. When CWD is in a repository
    that is not registered, stderr says so.
    """
    inventory = registered_inventory(registered)
    if current and len(inventory.unreadable) > 0:
        raise WorktreeError(unreadable_warning(inventory.unreadable[0]))
    app_errors: dict[str, str] = {}
    rows = collect_rows(drivers, inventory.worktrees, app_errors=app_errors)
    note_if_unregistered(cwd, registered)
    if as_json:
        process_error = None
        try:
            processes = processes_by_folder([row.worktree.path for row in rows])
        except WorktreeError as error:
            processes = None
            process_error = str(error)
        records = [
            {
                "label": row.worktree.label,
                "path": str(row.worktree.path),
                "state": row.state,
                "task": row.task,
                "error": row.error,
                "unsaved": None
                if row.unsaved is None
                else [revision.change_id for revision in row.unsaved],
                "processes": None
                if processes is None
                else [
                    process_record(process) for process in processes[row.worktree.path]
                ],
                "process_error": process_error,
                "open_errors": app_errors,
                "open": [
                    {"app": entry.driver.app_id, "id": entry.surface.id}
                    for entry in row.surfaces
                ],
            }
            for row in rows
        ]
        print(json.dumps(records, indent=2))
        return

    if len(rows) == 0:
        print("No worktrees; create one with: worktrees new NAME", file=sys.stderr)
        return
    for line in worktree_table(rows):
        print(line)
