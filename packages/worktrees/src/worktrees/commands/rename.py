"""rename: rename a worktree's jj workspace and every surface it is open in."""

from __future__ import annotations

import sys
from collections.abc import Sequence

from worktrees.labels import check_label_fits
from worktrees.messages import joined
from worktrees.operation import Operation
from worktrees.relabel import (
    Relabel,
    check_surface_ids,
    hand_relabel_lines,
    relabel_surfaces,
)
from worktrees.surfaces import OpenSurface, SurfaceDriver, surface_counts
from worktrees.worktree import (
    Repository,
    Worktree,
    WorktreeError,
    check_name_unused,
    display_path,
    main_checkout,
    rename_workspace,
)


def rename_worktree(
    worktree: Worktree,
    name: str,
    drivers: Sequence[SurfaceDriver],
    operation: Operation,
) -> None:
    """Rename WORKTREE to ``REPO/NAME``: its jj workspace, then its surfaces.

    The surfaces are every one it is open in, in every app in DRIVERS. NAME has
    passed check_worktree_name. The folder keeps its path and name. A new label
    longer than one app in DRIVERS accepts is refused first, even when NAME is
    WORKTREE's own name; otherwise NAME equal to WORKTREE's name changes
    nothing. Before anything changes, NAME is checked against the workspaces of
    WORKTREE's repository, as new checks it, and every app's surfaces are
    listed, so a refusal or an app that cannot be read leaves no surface under
    a label nothing matches. A surface already labelled ``REPO/NAME`` is left
    as it is and belongs to the worktree from then on.

    A surface that fails to rename after jj renamed the workspace does not
    stop the others; the summary is printed, and the WorktreeError raised
    gives each such surface's command to rename it by hand. The jj rename
    stands.
    """
    check_label_fits(worktree.repository_name, name, drivers)
    if name == worktree.name:
        print(f"{worktree.label} already has that name; nothing to rename")
        return
    repository = Repository(
        name=worktree.repository_name, checkout=main_checkout(worktree.path)
    )
    check_name_unused(name, worktree.path, repository)

    new_label = f"{worktree.repository_name}/{name}"
    to_rename: list[OpenSurface] = []
    adopted: list[OpenSurface] = []
    for driver in drivers:
        found = driver.surfaces_of(
            [worktree, Worktree(label=new_label, path=worktree.path)]
        )
        check_surface_ids(
            driver, [*found.get(worktree.label, []), *found.get(new_label, [])]
        )
        to_rename.extend(
            OpenSurface(driver=driver, surface=surface)
            for surface in found.get(worktree.label, [])
        )
        adopted.extend(
            OpenSurface(driver=driver, surface=surface)
            for surface in found.get(new_label, [])
        )

    renamed = rename_workspace(worktree, name)
    operation.target(renamed)
    operation.effects["renamed_from"] = worktree.label
    done, failures = relabel_surfaces(
        [Relabel(entry=entry, label=renamed.label) for entry in to_rename]
    )

    operation.effects["relabeled"] = [item.entry.surface.id for item in done]
    operation.details["failed_sessions"] = [
        item.entry.surface.id for item, _ in failures
    ]
    operation.details["adopted"] = [entry.surface.id for entry in adopted]
    print(
        _rename_summary(worktree, renamed, [relabel.entry for relabel in done], adopted)
    )
    if len(failures) > 0:
        _ = sys.stdout.flush()
        them = "it" if len(failures) == 1 else "them"
        kept = joined(surface_counts([relabel.entry for relabel, _ in failures]), "and")
        raise WorktreeError(
            f"{kept} kept the label {worktree.label}, "
            + f"which no worktree has now; rename {them} by hand:\n"
            + hand_relabel_lines(failures)
        )


def _rename_summary(
    worktree: Worktree,
    renamed: Worktree,
    done: Sequence[OpenSurface],
    adopted: Sequence[OpenSurface],
) -> str:
    """Say that WORKTREE became RENAMED, listing the surfaces renamed and adopted.

    DONE holds the surfaces renamed, and ADOPTED those already labelled for it.
    """
    summary = f"Renamed {worktree.label} to {renamed.label}"
    if len(done) > 0:
        summary += ", with " + joined(surface_counts(done), "and")
    else:
        summary += "; no session was renamed"
    if len(adopted) > 0:
        verb = "belongs" if len(adopted) == 1 else "belong"
        summary += f"; {joined(surface_counts(adopted), 'and')} already named {renamed.label} now {verb} to it"
    return f"{summary}; its folder stays {display_path(worktree.path)}"
