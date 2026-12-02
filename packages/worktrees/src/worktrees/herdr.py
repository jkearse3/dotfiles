"""The Herdr driver: a worktree's surfaces are Herdr app spaces named with its label.

It drives the Herdr desktop app's window through ``herdr-app`` and asks
herdr-core's ``hc`` which space the calling terminal is in. A space belongs
to a worktree only by having exactly the worktree's label as its name, so a
space the user opened in the worktree's folder, or renamed, is left alone.
Names are not unique: every space with the label belongs to the worktree.
Spaces on other machines never belong to one, since their folders are not
this machine's worktrees. Renaming a worktree renames its spaces with the
app's ``space.rename`` command.

With no Herdr window open, the app shows no spaces, so the driver reports
none, except to ``strict_surfaces_of``, which says no window is open; creating
a space then fails. The terminals of a closed window keep
running in herdr-core, where the commands' check for programs running in a
worktree still finds them.
"""

from __future__ import annotations

import functools
import json
import os
import shlex
import subprocess
from collections.abc import Sequence
from dataclasses import dataclass
from typing import cast, override

from worktrees.surfaces import NoWindowError, Surface, SurfaceDriver, SurfaceError
from worktrees.worktree import Worktree

# What herdr-app prints on stderr, after its own name, when no Herdr window
# is listening on its socket.
NO_WINDOW_MESSAGE = "no Herdr window"

# The herdr-core terminal label naming the app space a terminal is in.
SPACE_LABEL = "herdr.space"


class NoHerdrWindowError(NoWindowError):
    """No Herdr window is open on this machine to ask or act in."""


class HerdrDriver(SurfaceDriver):
    """Herdr app spaces as surfaces, in the Herdr window on this machine."""

    @property
    @override
    def app_id(self) -> str:
        return "herdr"

    @property
    @override
    def app_name(self) -> str:
        return "Herdr"

    @property
    @override
    def surface_noun(self) -> str:
        return "space"

    @property
    @override
    def max_label_bytes(self) -> int | None:
        # No limit on Herdr space names is known; the app accepts names longer
        # than Rex does.
        return None

    @override
    def surfaces_of(self, worktrees: Sequence[Worktree]) -> dict[str, list[Surface]]:
        try:
            return self.strict_surfaces_of(worktrees)
        except NoHerdrWindowError:
            return {}

    @override
    def strict_surfaces_of(
        self, worktrees: Sequence[Worktree]
    ) -> dict[str, list[Surface]]:
        labels = {worktree.label for worktree in worktrees}
        found: dict[str, list[Surface]] = {}
        for space in _local_spaces():
            if space.name in labels:
                found.setdefault(space.name, []).append(
                    Surface(id=space.space_id, label=space.name)
                )
        return found

    @override
    def create(self, worktree: Worktree) -> Surface:
        # space.new also shows the new space. The running window may predate
        # its focus argument, so it is not passed.
        request = {"name": worktree.label, "folder": str(worktree.path)}
        created = _herdr_app_json("do", "space.new", json.dumps(request))
        space_id = _string(created.get("space"))
        if space_id == "":
            raise SurfaceError(f"herdr-app space.new reported no space ID: {created}")
        return Surface(id=space_id, label=worktree.label)

    @override
    def focus(self, surface: Surface) -> bool:
        _ = _herdr_app_json("do", "space.select", json.dumps({"id": surface.id}))
        return True

    @override
    def describe(self, surface: Surface) -> str:
        space = next(
            (space for space in _local_spaces() if space.space_id == surface.id), None
        )
        if space is None:
            raise SurfaceError(f"the Herdr app has no space {surface.id}")
        tab_names = ", ".join(tab.name for tab in space.tabs)
        terminal_count = sum(tab.terminal_count for tab in space.tabs)
        return (
            f"Herdr space {surface.label}: {_count(len(space.tabs), 'tab')} ({tab_names}), "
            f"{_count(terminal_count, 'terminal')}"
        )

    @override
    def hosts_caller(self) -> bool:
        return _caller_space() != ""

    @override
    def holds_caller(self, surface: Surface) -> bool:
        return _caller_space() == surface.id

    @override
    def close(self, surface: Surface) -> None:
        _ = _herdr_app_json(
            "do", "space.close", json.dumps({"id": surface.id, "confirmed": True})
        )

    @override
    def rename(self, surface: Surface, label: str) -> None:
        _ = _herdr_app_json(*_rename_arguments(surface, label))

    @override
    def rename_command(self, surface: Surface, label: str) -> str:
        return shlex.join(["herdr-app", *_rename_arguments(surface, label)])


def _rename_arguments(surface: Surface, label: str) -> list[str]:
    """Return the herdr-app arguments that rename SURFACE's space LABEL.

    space.rename asks the person when given no name, and names the space
    after its first terminal's folder when given an empty one, so callers
    never pass an empty LABEL.
    """
    return ["do", "space.rename", json.dumps({"id": surface.id, "name": label})]


@dataclass(frozen=True)
class _Tab:
    """A tab of a Herdr space: its name and how many terminals it holds.

    The name is as the app shows it.
    """

    name: str
    terminal_count: int


@dataclass(frozen=True)
class _Space:
    """A space of the Herdr window on this machine, from ``herdr-app ls``."""

    space_id: str
    name: str
    tabs: tuple[_Tab, ...]


def _local_spaces() -> list[_Space]:
    """Return the Herdr window's spaces on this machine.

    Raises NoHerdrWindowError when no window is open, and SurfaceError when
    herdr-app fails otherwise.
    """
    spaces: list[_Space] = []
    for record in _list_of(_herdr_app_json("ls").get("spaces")):
        if record.get("machine") is not None:
            continue
        tabs = tuple(
            _Tab(
                name=_string(tab.get("name")),
                terminal_count=len(_list_of(tab.get("terminals"))),
            )
            for tab in _list_of(record.get("tabs"))
        )
        spaces.append(
            _Space(
                space_id=_string(record.get("id")),
                name=_string(record.get("name")),
                tabs=tabs,
            )
        )
    return spaces


@functools.cache
def _caller_space() -> str:
    """Return the ID of the Herdr space this process's terminal is in, or "" if none.

    The terminal is the one $HC_TERMINAL_ID names, and its space is its
    ``herdr.space`` label. herdr-core sets the variable in terminals outside
    the app too, and a program started from a Herdr terminal can carry it into
    another app, so a terminal hc cannot report, or one without the label,
    counts as outside the app rather than as a failure.
    """
    address = os.environ.get("HC_TERMINAL_ID", "")
    if address == "":
        return ""
    try:
        result = subprocess.run(
            ["hc", "get", address, "--json"],
            check=False,
            capture_output=True,
            text=True,
        )
    except OSError:
        return ""
    if result.returncode != 0:
        return ""
    try:
        record = _object(cast(object, json.loads(result.stdout)))
    except json.JSONDecodeError:
        return ""
    return _string(_object(record.get("labels")).get(SPACE_LABEL))


def _herdr_app_json(*arguments: str) -> dict[str, object]:
    """Return the JSON object ``herdr-app ARGUMENTS`` prints.

    Raises NoHerdrWindowError when no Herdr window is open, and SurfaceError
    when herdr-app fails otherwise or prints no JSON object.
    """
    command = " ".join(arguments[:2])
    try:
        result = subprocess.run(
            ["herdr-app", *arguments], check=False, capture_output=True, text=True
        )
    except OSError as error:
        raise SurfaceError(f"could not run herdr-app: {error}") from error
    if result.returncode != 0:
        if NO_WINDOW_MESSAGE in result.stderr:
            raise NoHerdrWindowError(
                "no Herdr window is open; open the Herdr app and run again"
            )
        raise SurfaceError(f"herdr-app {command} failed: {_failure_detail(result)}")
    try:
        return _object(cast(object, json.loads(result.stdout)))
    except json.JSONDecodeError as error:
        raise SurfaceError(
            f"herdr-app {command} printed invalid JSON: {error}"
        ) from error


def _failure_detail(result: subprocess.CompletedProcess[str]) -> str:
    """Return why a herdr-app call failed.

    That is the message of the ``{"error": MESSAGE}`` it replies, else its
    output.
    """
    output = result.stderr.strip()
    if output == "":
        output = result.stdout.strip()
    if output == "":
        return f"exited with {result.returncode}"
    try:
        message = _string(_object(cast(object, json.loads(output))).get("error"))
    except json.JSONDecodeError:
        message = ""
    return message if message != "" else output


def _count(number: int, noun: str) -> str:
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"


def _object(value: object) -> dict[str, object]:
    return cast(dict[str, object], value) if isinstance(value, dict) else {}


def _list_of(value: object) -> list[dict[str, object]]:
    return (
        [_object(item) for item in cast(list[object], value)]
        if isinstance(value, list)
        else []
    )


def _string(value: object) -> str:
    return value if isinstance(value, str) else ""
