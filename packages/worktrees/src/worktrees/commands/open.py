"""open: show a worktree in terminal apps, creating a surface where it has none."""

from __future__ import annotations

import sys
from collections.abc import Sequence

from worktrees.labels import label_limit_message
from worktrees.surfaces import SurfaceDriver, label_limit_breach
from worktrees.worktree import Worktree, WorktreeError


def open_in_apps(worktree: Worktree, apps: Sequence[SurfaceDriver]) -> None:
    """Show WORKTREE in each of APPS, creating a surface there where it has none.

    Where WORKTREE has several surfaces in an app, the first the app lists is
    shown. Showing selects the surface in the app's window on this machine;
    it never brings the app to the front. Every app is listed before any
    surface is created, and WorktreeError is raised, creating nothing, when
    WORKTREE's label is longer than an app it would create a surface in
    accepts.
    """
    listed = [
        (driver, driver.surfaces_of([worktree]).get(worktree.label, []))
        for driver in apps
    ]
    breach = label_limit_breach(
        worktree.label, [driver for driver, surfaces in listed if len(surfaces) == 0]
    )
    if breach is not None:
        raise WorktreeError(
            label_limit_message(
                breach, worktree.repository_name, renaming=worktree.label
            )
        )

    for driver, surfaces in listed:
        if len(surfaces) > 0:
            surface = surfaces[0]
        else:
            surface = driver.create(worktree)
            print(
                f"Created {driver.app_name} {driver.surface_noun} {worktree.label}",
                file=sys.stderr,
            )

        if not driver.focus(surface):
            print(
                f"No {driver.app_name} app on this machine to show {driver.surface_noun} {worktree.label} in",
                file=sys.stderr,
            )
