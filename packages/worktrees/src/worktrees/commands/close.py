"""Close a worktree's sessions, leaving its checkout alone."""

from __future__ import annotations

import sys
from collections.abc import Sequence

from worktrees.surfaces import (
    OpenSurface,
    SurfaceDriver,
    SurfaceError,
    open_surfaces,
)
from worktrees.worktree import Worktree, WorktreeError, main_checkout


def close_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], *, dry_run: bool
) -> None:
    """Show the sessions first, then close them unless this is a dry run."""
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) == 0:
        apps = " or ".join(driver.app_name for driver in drivers)
        print(
            f"{worktree.label} is not open in {apps}; nothing to close", file=sys.stderr
        )
        return

    describe_closures(surfaces)
    if dry_run:
        print("Dry run; nothing changed.")
        return
    close_surfaces(worktree, surfaces)


def describe_closures(surfaces: Sequence[OpenSurface]) -> None:
    """List the sessions, tabs and panes that closing them will end."""
    for entry in surfaces:
        print(f"Close {entry.driver.describe(entry.surface)}")
    _ = sys.stdout.flush()


def close_surfaces(worktree: Worktree, surfaces: Sequence[OpenSurface]) -> None:
    """Close the caller last, attempting to show the main checkout before it exits."""
    caller = next(
        (entry for entry in surfaces if entry.driver.holds_caller(entry.surface)), None
    )
    for entry in surfaces:
        if entry is not caller:
            entry.driver.close(entry.surface)
    if caller is not None:
        try:
            caller.driver.return_to_checkout(
                caller.surface, main_checkout(worktree.path)
            )
        except (SurfaceError, WorktreeError, OSError) as error:
            print(f"Could not show the main checkout: {error}", file=sys.stderr)
        caller.driver.close(caller.surface)
