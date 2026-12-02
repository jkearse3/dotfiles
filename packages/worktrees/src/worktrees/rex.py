"""The Rex driver: a worktree's surfaces are the Rex sessions labeled with its label.

It drives the Rex server through the ``rex`` command on PATH. Sessions carry
no metadata but their label, so a session belongs to a worktree only by
having exactly the worktree's label. Labels are not unique: every session
with the label belongs to the worktree. Renaming a worktree relabels its
sessions with ``rex session rename``.
"""

from __future__ import annotations

import json
import os
import shlex
import subprocess
from collections.abc import Sequence
from typing import cast, override

from worktrees.surfaces import Surface, SurfaceDriver, SurfaceError
from worktrees.worktree import Worktree


class RexDriver(SurfaceDriver):
    """Rex sessions as surfaces, shown in the Rex Mac app connected on this machine."""

    @property
    @override
    def app_id(self) -> str:
        return "rex"

    @property
    @override
    def app_name(self) -> str:
        return "Rex"

    @property
    @override
    def surface_noun(self) -> str:
        return "session"

    @property
    @override
    def max_label_bytes(self) -> int | None:
        # Rex refuses a longer label for rex new and rex session rename with
        # "label must be at most 128 characters"; a label within 128 bytes
        # fits whichever of the two Rex counts.
        return 128

    @override
    def surfaces_of(self, worktrees: Sequence[Worktree]) -> dict[str, list[Surface]]:
        return self.strict_surfaces_of(worktrees)

    @override
    def strict_surfaces_of(
        self, worktrees: Sequence[Worktree]
    ) -> dict[str, list[Surface]]:
        labels = {worktree.label for worktree in worktrees}
        found: dict[str, list[Surface]] = {}
        for session in _list_of(_rex_json("ls", "--json").get("sessions")):
            label = _string(session.get("label"))
            if label in labels:
                found.setdefault(label, []).append(
                    Surface(id=_string(session.get("session_id")), label=label)
                )
        return found

    @override
    def create(self, worktree: Worktree) -> Surface:
        created = _rex_json(
            "new", worktree.label, "--cwd", str(worktree.path), "--json"
        )
        session_id = _string(created.get("session_id"))
        if session_id == "":
            raise SurfaceError(f"rex new reported no session ID: {created}")
        return Surface(id=session_id, label=worktree.label)

    @override
    def focus(self, surface: Surface) -> bool:
        client_id = _local_app_client()
        if client_id is None:
            return False

        request = {
            "client_id": client_id,
            "action": "session.select",
            "args": {"session_id": surface.id},
            "origin": "cli",
        }
        _ = _rex_json("api", "call", "client.perform", json.dumps(request))
        return True

    @override
    def describe(self, surface: Surface) -> str:
        windows = _list_of(_session_view(surface).get("windows"))
        window_labels = ", ".join(_string(window.get("label")) for window in windows)
        pane_count = sum(
            len(_list_of(layer.get("blocks")))
            for window in windows
            for layer in _list_of(window.get("layers"))
        )
        return (
            f"Rex session {surface.label}: {_count(len(windows), 'tab')} ({window_labels}), "
            f"{_count(pane_count, 'pane')}"
        )

    @override
    def hosts_caller(self) -> bool:
        return os.environ.get("REX_BLOCK", "") != ""

    @override
    def holds_caller(self, surface: Surface) -> bool:
        # Rex sets REX_BLOCK in each terminal it runs: the ID of that terminal's block.
        block_id = os.environ.get("REX_BLOCK", "")
        if block_id == "":
            return False
        return any(
            _string(block.get("block_id")) == block_id
            for window in _list_of(_session_view(surface).get("windows"))
            for layer in _list_of(window.get("layers"))
            for block in _list_of(layer.get("blocks"))
        )

    @override
    def close(self, surface: Surface) -> None:
        _ = _rex("kill", surface.id)

    @override
    def rename(self, surface: Surface, label: str) -> None:
        _ = _rex(*_rename_arguments(surface, label))

    @override
    def rename_command(self, surface: Surface, label: str) -> str:
        return shlex.join(["rex", *_rename_arguments(surface, label)])


def _rename_arguments(surface: Surface, label: str) -> list[str]:
    """Return the rex arguments that relabel SURFACE's session LABEL."""
    return ["session", "rename", surface.id, label]


def _session_view(surface: Surface) -> dict[str, object]:
    """Return what SURFACE's session shows: its windows, each with layers of blocks.

    Windows are tabs, and blocks are panes.
    """
    return _rex_json(
        "api", "call", "session.view", json.dumps({"session_id": surface.id})
    )


def _local_app_client() -> str | None:
    """Return the Rex Mac app connected to the server over its local socket.

    When several are, the newest is returned. An app connected over Tailscale
    runs on another machine, where showing the session would not reach the user
    at this one.
    """
    clients = _list_of(_rex_json("api", "call", "client.list", "{}").get("clients"))
    local_apps = [
        client
        for client in clients
        if _string(_object(client.get("info")).get("kind")) == "app"
        and _string(_object(client.get("principal")).get("transport")) == "unix"
    ]
    if len(local_apps) == 0:
        return None
    newest = max(local_apps, key=lambda client: _string(client.get("connected_at")))
    return _string(newest.get("client_id"))


def _rex_json(*arguments: str) -> dict[str, object]:
    output = _rex(*arguments)
    try:
        return _object(json.loads(output))
    except json.JSONDecodeError as error:
        raise SurfaceError(
            f"rex {arguments[0]} printed invalid JSON: {error}"
        ) from error


def _rex(*arguments: str) -> str:
    try:
        result = subprocess.run(
            ["rex", *arguments], check=False, capture_output=True, text=True
        )
    except OSError as error:
        raise SurfaceError(f"could not run rex: {error}") from error
    if result.returncode != 0:
        message = result.stderr.strip()
        if message == "":
            message = f"exited with {result.returncode}"
        raise SurfaceError(f"rex {' '.join(arguments[:3])} failed: {message}")
    return result.stdout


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
