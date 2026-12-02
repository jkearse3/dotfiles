"""close: close every surface a worktree is open in."""

from __future__ import annotations

import sys
from collections.abc import Sequence

from worktrees.surfaces import SurfaceDriver, open_surfaces
from worktrees.worktree import Worktree


def close_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], *, dry_run: bool
) -> None:
    """Close every surface WORKTREE is open in, in every app, ending their programs.

    WORKTREE's folder is left alone. A worktree open nowhere is already closed:
    that is reported, and is no failure. Every surface is listed before any
    closes, and one holding this process closes last, so the list is seen and
    the other surfaces close even when close runs inside one of them.
    """
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) == 0:
        apps = " or ".join(driver.app_name for driver in drivers)
        print(
            f"{worktree.label} is not open in {apps}; nothing to close", file=sys.stderr
        )
        return

    surfaces.sort(key=lambda entry: entry.driver.holds_caller(entry.surface))
    for entry in surfaces:
        print(f"Close {entry.driver.describe(entry.surface)}")
    if dry_run:
        print("Dry run; nothing changed.")
        return
    _ = sys.stdout.flush()
    for entry in surfaces:
        entry.driver.close(entry.surface)
