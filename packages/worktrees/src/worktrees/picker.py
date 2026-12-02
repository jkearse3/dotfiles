"""Picking a worktree in fzf when a command is given none."""

from __future__ import annotations

import os
import subprocess
from collections.abc import Sequence
from pathlib import Path

from worktrees.listing import collect_rows, note_if_unregistered, worktree_table
from worktrees.surfaces import SurfaceDriver
from worktrees.worktree import Inventory, Repository, Worktree, WorktreeError


class PickerUnavailableError(WorktreeError):
    """fzf, which picks a worktree when none is given, could not be started."""


# fzf's exit statuses when the user closes it without choosing: no line matched
# the query, or the user pressed Esc or ctrl-c.
FZF_NO_MATCH = 1


FZF_INTERRUPTED = 130


def pick_worktree(
    drivers: Sequence[SurfaceDriver],
    cwd: Path,
    inventory: Inventory,
    registered: Sequence[Repository],
    *,
    command: str,
) -> Worktree | None:
    """Ask in fzf which worktree COMMAND, such as open, should act on.

    Returns None when the user picks none. Every worktree in INVENTORY is
    offered, including ones COMMAND would refuse, so picking one shows why
    rather than leaving it missing from the list. The worktree CWD is in, if
    any, is listed first, where fzf's cursor starts, so Enter picks it; the
    rest follow by label. When CWD is in a repository not in REGISTERED, stderr
    says so.

    fzf is $WORKTREES_FZF_PATH, else fzf on PATH. Raises
    PickerUnavailableError when fzf cannot be started, and WorktreeError when
    there are no worktrees or fzf fails.
    """
    note_if_unregistered(cwd, registered)
    rows = collect_rows(drivers, inventory.worktrees)
    if len(rows) == 0:
        raise WorktreeError("no worktrees; create one with: worktrees new NAME")
    rows.sort(key=lambda row: not cwd.is_relative_to(row.worktree.path.resolve()))

    # Each line carries its label, hidden by --with-nth, ahead of the table line shown.
    header, *lines = worktree_table(rows)
    choices = "".join(
        f"{row.worktree.label}\t{line}\n" for row, line in zip(rows, lines)
    )
    fzf = os.environ.get("WORKTREES_FZF_PATH", "fzf")
    fzf_command = [
        fzf,
        "--delimiter=\t",
        "--with-nth=2..",
        f"--header={header}",
        f"--prompt={command.capitalize()} worktree> ",
    ]
    try:
        result = subprocess.run(
            fzf_command, input=choices, stdout=subprocess.PIPE, text=True, check=False
        )
    except OSError as error:
        raise PickerUnavailableError(
            f"no WORKTREE given, and fzf could not run to pick one: {error}"
        ) from error
    if result.returncode in (FZF_NO_MATCH, FZF_INTERRUPTED):
        return None
    if result.returncode != 0:
        raise WorktreeError(f"fzf exited with {result.returncode}")

    label = result.stdout.split("\t", 1)[0]
    return next(row.worktree for row in rows if row.worktree.label == label)
