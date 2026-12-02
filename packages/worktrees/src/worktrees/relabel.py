"""Relabelling surfaces in place.

Renaming a worktree or a repository and migrating the registry share it.
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass

from worktrees.surfaces import OpenSurface, Surface, SurfaceDriver, SurfaceError


def check_surface_ids(driver: SurfaceDriver, surfaces: Sequence[Surface]) -> None:
    """Raise SurfaceError when one of SURFACES has no ID to relabel it by.

    SURFACES are as DRIVER's app listed them.
    """
    for surface in surfaces:
        if surface.id == "":
            raise SurfaceError(
                f"{driver.app_name} listed a {driver.surface_noun} {surface.label} without an ID"
            )


@dataclass(frozen=True)
class Relabel:
    """A surface to give the label LABEL in place."""

    entry: OpenSurface
    label: str


def relabel_surfaces(
    relabels: Sequence[Relabel],
) -> tuple[list[Relabel], list[tuple[Relabel, SurfaceError]]]:
    """Give each surface in RELABELS its new label in place.

    Returns those relabelled and those that failed, with why. A failure does
    not stop the others.
    """
    done: list[Relabel] = []
    failures: list[tuple[Relabel, SurfaceError]] = []
    for relabel in relabels:
        try:
            relabel.entry.driver.rename(relabel.entry.surface, relabel.label)
        except SurfaceError as error:
            failures.append((relabel, error))
        else:
            done.append(relabel)
    return done, failures


def hand_relabel_lines(failures: Sequence[tuple[Relabel, SurfaceError]]) -> str:
    """List each of FAILURES with why it failed.

    Each also gets the command that relabels it by hand.
    """
    return "\n".join(
        f"- {relabel.entry.driver.app_name} {relabel.entry.driver.surface_noun} {relabel.entry.surface.id}: {error}\n"
        + f"  rename it with: {relabel.entry.driver.rename_command(relabel.entry.surface, relabel.label)}"
        for relabel, error in failures
    )
