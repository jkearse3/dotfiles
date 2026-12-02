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
    worktree_references,
    worktree_table,
)
from worktrees.surfaces import SurfaceDriver
from worktrees.worktree import Repository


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
) -> None:
    """Print every REGISTERED repository's worktrees as a table, or JSON with AS_JSON.

    The JSON is an array of objects. Each object's ``open`` lists where the
    worktree is open, as the app's key and its ID for the surface; an empty
    list means it is open nowhere. When CWD is in a repository that is not
    registered, stderr says so.
    """
    rows = collect_rows(drivers, registered_inventory(registered).worktrees)
    note_if_unregistered(cwd, registered)
    if as_json:
        records = [
            {
                "label": row.worktree.label,
                "path": str(row.worktree.path),
                "state": row.state,
                "task": row.task,
                "error": row.error,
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
