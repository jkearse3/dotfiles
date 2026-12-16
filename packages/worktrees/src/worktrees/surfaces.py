"""Surfaces: the terminal app containers worktrees open in, behind one driver interface.

A surface is the top-level container a terminal app shows a worktree's terminals
in, such as a Rex session. A worktree can be open in any
number of surfaces, across apps and within one. The commands reach a terminal
app only through SurfaceDriver, so supporting another app means writing
another driver and adding it to ``all_drivers``; ``--app`` then accepts its
``app_id``. "Surface" is this code's word only: what users see is each app's
own noun, such as ``session``.

Each driver decides which of its surfaces belong to a worktree, from the
worktree's label (``REPO/NAME``) or its path, and touches no surface the
commands do not name, so surfaces for work outside any worktree are left
alone. Renaming a worktree renames its surfaces in place through the
driver, so they keep belonging to it. A driver also declares the longest
label its app accepts, so the commands refuse a longer one before changing
anything rather than failing inside the app.
"""

from __future__ import annotations

import sys
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Protocol, override

from worktrees.messages import PROGRAM, counted_noun
from worktrees.worktree import Worktree


class SurfaceError(Exception):
    """A concise, user-facing failure from a terminal app."""


@dataclass(frozen=True)
class Surface:
    """A terminal app container: the app's ID for it and its label."""

    id: str
    label: str


class SurfaceDriver(Protocol):
    """What the commands need from a terminal app.

    Each method raises SurfaceError when the app fails.
    """

    @property
    def app_id(self) -> str:
        """The terminal app's stable key for scripts, such as ``rex``.

        It is the key ``list --json`` reports.
        """
        ...

    @property
    def app_name(self) -> str:
        """The terminal app's name for messages, such as ``Rex``."""
        ...

    @property
    def surface_noun(self) -> str:
        """What the app calls a surface, for messages, such as ``session``."""
        ...

    @property
    def max_label_bytes(self) -> int | None:
        """The longest label the app accepts for a surface, in UTF-8 bytes.

        It is None when the app accepts any length.
        """
        ...

    def surfaces_of(self, worktrees: Sequence[Worktree]) -> dict[str, list[Surface]]:
        """Return the surfaces belonging to each of WORKTREES, keyed by label.

        A worktree with none is absent. An app with nowhere to show surfaces,
        such as one whose window is closed, has none.
        """
        ...

    def strict_surfaces_of(
        self, worktrees: Sequence[Worktree]
    ) -> dict[str, list[Surface]]:
        """Return what surfaces_of does, unless the app has nowhere to show surfaces.

        Where surfaces_of reports none because the app has nowhere to show
        surfaces, this raises SurfaceError instead. repo migrate uses it to
        tell an app it could not check from one with no surfaces to relabel.
        """
        ...

    def create(self, worktree: Worktree) -> Surface:
        """Create a surface for WORKTREE whose first terminal starts in its path.

        The surface is not necessarily shown.
        """
        ...

    def focus(self, surface: Surface) -> bool:
        """Show SURFACE in the app on this machine.

        Returns False when no app window here can show it.
        """
        ...

    def describe(self, surface: Surface) -> str:
        """Return one line saying what closing SURFACE closes.

        What it closes includes, for example, its tabs and panes.
        """
        ...

    def hosts_caller(self) -> bool:
        """Whether this process runs in one of the app's terminals.

        If so, the app is the one open acts in by default.
        """
        ...

    def holds_caller(self, surface: Surface) -> bool:
        """Whether this process runs in a terminal of SURFACE.

        If so, closing SURFACE ends it.
        """
        ...

    def return_to_checkout(self, caller: Surface, checkout: Path) -> None:
        """Show an unambiguous existing session for CHECKOUT in the caller's app."""
        ...

    def close(self, surface: Surface) -> None:
        """Close SURFACE and end every program running in it."""
        ...

    def rename(self, surface: Surface, label: str) -> None:
        """Give SURFACE the label LABEL in place.

        SURFACE keeps its ID, terminals, and the programs running in them.
        """
        ...

    def rename_command(self, surface: Surface, label: str) -> str:
        """Return the shell command that does what ``rename(SURFACE, LABEL)`` does.

        The command is for someone to run by hand.
        """
        ...


@dataclass(frozen=True)
class LabelLimitBreach:
    """A label longer than a terminal app accepts.

    It holds the app's driver, the label, and both lengths in UTF-8 bytes.
    """

    driver: SurfaceDriver
    label: str
    label_bytes: int
    max_label_bytes: int

    @override
    def __str__(self) -> str:
        """Say what is too long.

        For example,
        ``dotfiles/x is 140 bytes; Rex session labels hold at most 128``.
        """
        return (
            f"{self.label} is {self.label_bytes} bytes; "
            + f"{self.driver.app_name} {self.driver.surface_noun} labels hold at most {self.max_label_bytes}"
        )


def label_limit_breach(
    label: str, drivers: Sequence[SurfaceDriver]
) -> LabelLimitBreach | None:
    """Return how LABEL breaks the label limit of one of DRIVERS' apps.

    Returns None when every one of them accepts it. Lengths are UTF-8 bytes,
    which are never fewer than characters, so a label within an app's limit
    fits whether the app counts bytes or characters. Where LABEL is too long
    for several apps, the one with the smallest limit is named.
    """
    label_bytes = len(label.encode())
    breaches = [
        LabelLimitBreach(
            driver=driver, label=label, label_bytes=label_bytes, max_label_bytes=limit
        )
        for driver in drivers
        if (limit := driver.max_label_bytes) is not None and label_bytes > limit
    ]
    return min(breaches, key=lambda breach: breach.max_label_bytes, default=None)


def all_drivers() -> list[SurfaceDriver]:
    """Return a driver for every supported terminal app, in a fixed order.

    list and remove look in all of them; open and close act in the ones
    ``--app`` names, and close in all of them without it. Listings name the
    apps in this order. Creating a driver contacts no app.
    """
    from worktrees.rex import RexDriver

    return [RexDriver()]


@dataclass(frozen=True)
class OpenSurface:
    """A surface a worktree is open in, with the driver for its app."""

    driver: SurfaceDriver
    surface: Surface


def open_surfaces(
    worktree: Worktree, drivers: Sequence[SurfaceDriver]
) -> list[OpenSurface]:
    """Return every surface WORKTREE is open in, app by app in DRIVERS order.

    Raises SurfaceError when an app fails.
    """
    return [
        OpenSurface(driver=driver, surface=surface)
        for driver in drivers
        for surface in driver.surfaces_of([worktree]).get(worktree.label, [])
    ]


def surfaces_by_label(
    drivers: Sequence[SurfaceDriver],
    worktrees: Sequence[Worktree],
    *,
    errors: dict[str, str] | None = None,
) -> dict[str, list[OpenSurface]]:
    """Return the surfaces each of WORKTREES is open in, by label.

    They come app by app in DRIVERS order. A worktree open nowhere has no
    entry. An app that fails leaves its surfaces out, with a warning, rather
    than failing the caller.
    """
    surfaces: dict[str, list[OpenSurface]] = {}
    for driver in drivers:
        try:
            found = driver.surfaces_of(worktrees)
        except SurfaceError as error:
            if errors is not None:
                errors[driver.app_id] = str(error)
            print(
                f"{PROGRAM}: warning: {driver.app_name} {driver.surface_noun}s unknown: {error}",
                file=sys.stderr,
            )
            continue
        for label, app_surfaces in found.items():
            surfaces.setdefault(label, []).extend(
                OpenSurface(driver=driver, surface=surface) for surface in app_surfaces
            )
    return surfaces


def surface_counts(surfaces: Sequence[OpenSurface]) -> list[str]:
    """Count SURFACES per app, such as ``2 Rex sessions``."""
    return [
        counted_noun(count, f"{driver.app_name} {driver.surface_noun}")
        for driver, count in surfaces_per_app(surfaces)
    ]


def surfaces_per_app(
    surfaces: Sequence[OpenSurface],
) -> list[tuple[SurfaceDriver, int]]:
    """Count SURFACES per app, in the order the apps first appear."""
    counts: dict[str, tuple[SurfaceDriver, int]] = {}
    for entry in surfaces:
        driver, count = counts.get(entry.driver.app_id, (entry.driver, 0))
        counts[entry.driver.app_id] = (driver, count + 1)
    return list(counts.values())
