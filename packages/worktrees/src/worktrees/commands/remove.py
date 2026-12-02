"""remove: delete a worktree's folder once nothing uses it and its work is safe.

Nothing uses it once it is open nowhere and idle.
"""

from __future__ import annotations

import sys
from collections.abc import Sequence
from pathlib import Path

from worktrees.messages import counted_noun
from worktrees.processes import processes_working_in
from worktrees.refusals import processes_blocker, refusal, unsaved_work_blocker
from worktrees.surfaces import SurfaceDriver, open_surfaces, surfaces_per_app
from worktrees.worktree import Worktree, delete_checkout, read_status


def remove_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], *, cwd: Path, dry_run: bool
) -> None:
    """Delete WORKTREE's checkout, refusing while it is in use or has unsaved work.

    It is in use while it is open in any app's surface or programs run in it.
    Unsaved work is as reset_worktree defines it; programs are those
    ``processes_working_in`` finds, which also catches apps with no driver.
    When the programs cannot be listed, nothing is deleted. Every reason to
    refuse is reported at once, each with the commands that clear it. The
    worktree's revisions stay in the repository; ignored files in its checkout,
    such as build output, are deleted with it. When CWD is inside the checkout,
    the caller is told to leave the deleted directory.
    """
    blockers: list[str] = []
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) > 0:
        places = " and ".join(
            counted_noun(count, f"{driver.app_name} {driver.surface_noun}")
            for driver, count in surfaces_per_app(surfaces)
        )
        them = "it" if len(surfaces) == 1 else "them"
        blockers.append(
            f"it is open in {places}; close {them} with: worktrees close {worktree.label}"
        )
    processes = processes_working_in(worktree.path)
    if len(processes) > 0:
        blockers.append(processes_blocker(processes))
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        blockers.append(unsaved_work_blocker(worktree, unsaved))
    if len(blockers) > 0:
        raise refusal("remove", worktree, blockers)

    plan = f"Remove {worktree.label}: delete its folder {worktree.path}; its revisions stay in the repository"
    if dry_run:
        delete_checkout(worktree, dry_run=True)
        print(plan)
        print("Dry run; nothing changed.")
        return

    print(plan)
    _ = sys.stdout.flush()
    checkout = worktree.path.resolve()
    delete_checkout(worktree, dry_run=False)
    if cwd == checkout or checkout in cwd.parents:
        print(
            f"This shell's directory was inside {worktree.path}, which is gone; cd elsewhere",
            file=sys.stderr,
        )
