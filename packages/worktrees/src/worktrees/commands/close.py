"""Close a worktree's sessions, leaving its checkout alone."""

from __future__ import annotations

import sys
from collections.abc import Sequence

from worktrees.operation import Operation, checkout_identity
from worktrees.surfaces import (
    OpenSurface,
    SurfaceDriver,
    SurfaceError,
    open_surfaces,
)
from worktrees.worktree import Worktree, WorktreeError, main_checkout


def close_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], operation: Operation
) -> None:
    """Show the sessions first, then close them unless this is a dry run."""
    surfaces = open_surfaces(worktree, drivers)
    if operation.noninteractive:
        operation.check_plan(
            worktree,
            checkout_identity(worktree),
            surfaces,
            apps=sorted(driver.app_id for driver in drivers),
        )
    if len(surfaces) == 0:
        apps = " or ".join(driver.app_name for driver in drivers)
        print(
            f"{worktree.label} is not open in {apps}; nothing to close", file=sys.stderr
        )
        return

    if not operation.as_json:
        describe_closures(surfaces)
    if operation.dry_run:
        print("Dry run; nothing changed.")
        return
    close_surfaces(worktree, surfaces, operation)


def describe_closures(surfaces: Sequence[OpenSurface]) -> None:
    """List the sessions, tabs and panes that closing them will end."""
    for entry in surfaces:
        print(f"Close {entry.driver.describe(entry.surface)}")
    _ = sys.stdout.flush()


def close_surfaces(
    worktree: Worktree, surfaces: Sequence[OpenSurface], operation: Operation
) -> None:
    """Close the caller last, attempting to show the main checkout before it exits."""
    caller = next(
        (entry for entry in surfaces if entry.driver.holds_caller(entry.surface)), None
    )
    closed: list[str] = []

    def close(entry: OpenSurface) -> None:
        entry.driver.close(entry.surface)
        closed.append(entry.surface.id)
        operation.effects["closed"] = closed

    for entry in surfaces:
        if entry is not caller:
            close(entry)
    if caller is not None:
        try:
            caller.driver.return_to_checkout(
                caller.surface, main_checkout(worktree.path)
            )
        except (SurfaceError, WorktreeError, OSError) as error:
            print(f"Could not show the main checkout: {error}", file=sys.stderr)
        close(caller)
