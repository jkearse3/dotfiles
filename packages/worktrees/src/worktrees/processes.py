"""Programs in a worktree's folder, which remove must not delete from under them.

A program counts when its working directory is the folder or inside it,
whichever terminal app, or none, started it, so the check covers apps that
have no driver. Programs with only a file open inside the folder are not
found; shells and editors sit in the project they work on.
"""

from __future__ import annotations

import os
import subprocess
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

from worktrees.worktree import WorktreeError


@dataclass(frozen=True)
class Process:
    """A running program: its process ID, command name, and working directory."""

    pid: int
    command: str
    cwd: Path


def processes_working_in(folder: Path) -> list[Process]:
    """Return every process whose working directory is FOLDER or inside it.

    They are sorted by process ID. This process and the processes that started
    it, such as the shell that ran the command, are left out, so a command run
    from inside FOLDER does not count itself. Raises WorktreeError when lsof,
    $WORKTREES_LSOF_PATH else lsof on PATH, cannot list the processes.
    """
    return processes_by_folder([folder])[folder]


def processes_by_folder(folders: Sequence[Path]) -> dict[Path, list[Process]]:
    """Group a single lsof snapshot by enclosing worktree, excluding the caller."""
    found: dict[Path, list[Process]] = {folder: [] for folder in folders}
    if len(found) == 0:
        return found
    roots = {folder.resolve(): folder for folder in folders}
    processes, parents = _list_processes()
    callers = _ancestors(os.getpid(), parents)
    for process in sorted(processes, key=lambda entry: entry.pid):
        if process.pid in callers:
            continue
        for directory in (process.cwd, *process.cwd.parents):
            if directory in roots:
                found[roots[directory]].append(process)
    return found


def process_record(process: Process) -> dict[str, object]:
    """Describe the process without exposing command-line arguments."""
    return {"pid": process.pid, "command": process.command, "cwd": str(process.cwd)}


def _list_processes() -> tuple[list[Process], dict[int, int]]:
    """Return every process lsof can see with its working directory.

    Each process's parent ID is returned too.
    """
    lsof = os.environ.get("WORKTREES_LSOF_PATH", "lsof")
    # +c 0 keeps whole command names; -w, -n, and -P skip warnings and name lookups.
    command = [lsof, "-w", "-n", "-P", "+c", "0", "-d", "cwd", "-F", "pcRn"]
    try:
        # Run from / so lsof's own working directory is never inside the folder.
        result = subprocess.run(
            command, cwd="/", capture_output=True, text=True, check=False
        )
    except OSError as error:
        raise WorktreeError(
            f"could not list running programs with lsof: {error}"
        ) from error
    if result.returncode != 0:
        message = result.stderr.strip()
        detail = message if message != "" else f"it exited with {result.returncode}"
        raise WorktreeError(f"could not list running programs with lsof: {detail}")
    return _parse_lsof_fields(result.stdout)


def _parse_lsof_fields(output: str) -> tuple[list[Process], dict[int, int]]:
    """Parse lsof's -F pcRn output.

    Per process, ``p`` gives its ID, ``R`` its parent's, ``c`` its command, and
    ``n`` its cwd.
    """
    processes: list[Process] = []
    parents: dict[int, int] = {}
    pid = -1
    command = ""
    for line in output.splitlines():
        field, value = line[:1], line[1:]
        match field:
            case "p":
                pid = int(value)
                command = ""
            case "R":
                parents[pid] = int(value)
            case "c":
                command = value
            case "n":
                processes.append(Process(pid=pid, command=command, cwd=Path(value)))
            case _:
                pass
    return processes, parents


def _ancestors(pid: int, parents: dict[int, int]) -> set[int]:
    """Return PID and every process above it in PARENTS, the chain that started it."""
    chain: set[int] = set()
    while pid not in chain and pid > 0:
        chain.add(pid)
        pid = parents.get(pid, 0)
    return chain
