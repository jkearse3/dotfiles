"""Remove a worktree after checking its sessions, processes and jj revisions."""

from __future__ import annotations

import os
import shlex
import subprocess
import sys
import tempfile
import time
from collections.abc import Sequence
from pathlib import Path

from worktrees.commands.close import close_surfaces, describe_closures
from worktrees.messages import counted_noun
from worktrees.processes import processes_working_in
from worktrees.refusals import processes_blocker, refusal, unsaved_work_blocker
from worktrees.registry import registered_repositories
from worktrees.surfaces import (
    OpenSurface,
    SurfaceDriver,
    SurfaceError,
    all_drivers,
    open_surfaces,
    surfaces_per_app,
)
from worktrees.worktree import (
    Worktree,
    WorktreeError,
    delete_checkout,
    read_status,
    repository_worktrees,
)


def remove_worktree(
    worktree: Worktree,
    drivers: Sequence[SurfaceDriver],
    *,
    cwd: Path,
    dry_run: bool,
    close: bool,
    implicit: bool,
) -> None:
    """Confirm combined removal and implicit removal from inside the checkout.

    Named and picker-selected plain removals retain their existing behavior.
    A session may own some of the processes in the checkout. Only after it
    closes can we tell which processes remain and must block deletion.
    """
    inside = cwd.is_relative_to(worktree.path.resolve())
    surfaces = open_surfaces(worktree, drivers)
    closing = surfaces if close else []
    _check_removal(worktree, surfaces, closing=close)
    if len(closing) > 0:
        describe_closures(closing)
    plan = f"Remove {worktree.label}: delete its folder {worktree.path} (including ignored files); its revisions stay in the repository"
    confirm = close or (implicit and inside)
    if dry_run or confirm:
        delete_checkout(worktree, dry_run=True)
    identity = _checkout_identity(worktree) if confirm else None
    print(plan, flush=True)
    if dry_run:
        print("Dry run; nothing changed.")
        return

    if identity is not None:
        print("Proceed? [y/N] ", file=sys.stderr, end="", flush=True)
        if sys.stdin.readline().strip().lower() not in ("y", "yes"):
            raise WorktreeError("removal cancelled")
        approved = _session_ids(closing)
        # A detached Rex block may be absent from the session view even
        # though destroying its session will still end this command.
        if len(approved) > 0:
            _remove_independently(worktree, identity, approved)
        else:
            _finish_removal(worktree, drivers, identity, approved)
    else:
        delete_checkout(worktree, dry_run=False)
    if inside:
        print(
            f"This shell's directory was inside {worktree.path}, which is gone; cd elsewhere",
            file=sys.stderr,
        )


def _check_removal(
    worktree: Worktree,
    surfaces: Sequence[OpenSurface],
    *,
    closing: bool = False,
    wait_for_exit: bool = False,
) -> None:
    """Report all blockers. Only the preflight may allow sessions and processes."""
    blockers: list[str] = []
    if len(surfaces) > 0 and not closing:
        places = " and ".join(
            counted_noun(count, f"{driver.app_name} {driver.surface_noun}")
            for driver, count in surfaces_per_app(surfaces)
        )
        them = "it" if len(surfaces) == 1 else "them"
        blockers.append(
            f"it is open in {places}; close {them} with: worktrees close {shlex.quote(worktree.label)}"
        )
    processes = processes_working_in(worktree.path)
    if len(processes) > 0 and closing and len(surfaces) > 0:
        print("Programs still running after close will prevent removal:")
        for process in processes:
            print(f"    {process.pid}  {process.command}  {process.cwd}")
    else:
        # Rex may acknowledge a close before its shells have exited.
        deadline = time.monotonic() + 2
        while len(processes) > 0 and wait_for_exit and time.monotonic() < deadline:
            time.sleep(0.1)
            processes = processes_working_in(worktree.path)
        if len(processes) > 0:
            blockers.append(processes_blocker(processes))
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        blockers.append(unsaved_work_blocker(worktree, unsaved))
    if len(blockers) > 0:
        raise refusal(
            "remove", worktree, blockers, retry_options=("--close",) if closing else ()
        )


def _session_ids(surfaces: Sequence[OpenSurface]) -> list[str]:
    return sorted(f"{entry.driver.app_id}/{entry.surface.id}" for entry in surfaces)


def _checkout_identity(worktree: Worktree) -> str:
    """Verify the registered label and path still agree, then identify the directory.

    Renaming a repository or workspace leaves the checkout's inode unchanged.
    """
    repository = next(
        (
            repo
            for repo in registered_repositories()
            if repo.name == worktree.repository_name
        ),
        None,
    )
    if repository is None or worktree not in repository_worktrees(repository):
        raise WorktreeError(f"{worktree.label} changed; retry removal")
    stat = worktree.path.stat()
    return f"{stat.st_dev}/{stat.st_ino}"


def _finish_removal(
    worktree: Worktree,
    drivers: Sequence[SurfaceDriver],
    identity: str,
    approved: list[str],
) -> None:
    """Close only the confirmed sessions, then repeat the ordinary deletion checks."""
    surfaces = open_surfaces(worktree, drivers)
    if _session_ids(surfaces) != approved or _checkout_identity(worktree) != identity:
        raise WorktreeError(f"{worktree.label} or its sessions changed; retry removal")
    if len(surfaces) > 0:
        unsaved = read_status(worktree).unsaved
        if len(unsaved) > 0:
            raise refusal(
                "remove",
                worktree,
                [unsaved_work_blocker(worktree, unsaved)],
                retry_options=("--close",),
            )
        close_surfaces(worktree, surfaces)
    _check_removal(
        worktree, open_surfaces(worktree, drivers), wait_for_exit=bool(surfaces)
    )
    if _checkout_identity(worktree) != identity:
        raise WorktreeError(f"{worktree.label} changed; retry removal")
    delete_checkout(worktree, dry_run=False)


def _remove_independently(
    worktree: Worktree, identity: str, approved: list[str]
) -> None:
    """Run outside the dying terminal, retaining an exit status if the caller survives.

    A temporary file keeps the worker's output writable after the terminal
    disappears. The Nix entry point adds this package to sys.path in-process,
    so give the fresh interpreter that path explicitly.
    """
    with tempfile.TemporaryFile(mode="w+") as output:
        result = subprocess.run(
            [
                sys.executable,
                "-P",
                "-m",
                "worktrees.commands.remove",
                worktree.label,
                str(worktree.path),
                identity,
                *approved,
            ],
            env={**os.environ, "PYTHONPATH": str(Path(__file__).resolve().parents[2])},
            start_new_session=True,
            cwd="/",
            stdin=subprocess.DEVNULL,
            stdout=output,
            stderr=subprocess.STDOUT,
            check=False,
        )
        _ = output.seek(0)
        message = output.read().strip()
        if result.returncode != 0:
            raise WorktreeError(
                message if message != "" else f"cleanup failed for {worktree.label}"
            )
        if message != "":
            print(message, file=sys.stderr)


def _worker() -> int:
    """Finish the confirmed plan even when Rex terminates the parent shell."""
    label, folder, identity, *approved = sys.argv[1:]
    try:
        _finish_removal(
            Worktree(label=label, path=Path(folder)), all_drivers(), identity, approved
        )
    except (WorktreeError, SurfaceError, OSError) as error:
        print(error, file=sys.stderr)
        if sys.platform == "darwin" and os.getppid() == 1:
            # Pass the message as data, never as AppleScript source.
            _ = subprocess.run(
                [
                    "/usr/bin/osascript",
                    "-e",
                    'on run argv\n display notification (item 1 of argv) with title "Worktrees"\nend run',
                    f"Could not remove {label}. Check worktrees remove --dry-run {shlex.quote(label)}",
                ],
                check=False,
            )
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(_worker())
