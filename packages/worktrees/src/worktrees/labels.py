"""Label limits: refusing a worktree or repository name whose label one of the terminal apps would not accept."""

from __future__ import annotations

from collections.abc import Sequence

from worktrees.surfaces import LabelLimitBreach, SurfaceDriver, label_limit_breach
from worktrees.worktree import WorktreeError


def check_label_fits(
    repository_name: str, name: str, drivers: Sequence[SurfaceDriver]
) -> None:
    """Raise WorktreeError when label ``REPOSITORY_NAME/NAME`` is longer than one of DRIVERS' apps accepts.

    The message says how many UTF-8 bytes NAME may have. new and rename run
    it before changing anything.
    """
    breach = label_limit_breach(f"{repository_name}/{name}", drivers)
    if breach is None:
        return
    raise WorktreeError(label_limit_message(breach, repository_name, renaming=None))


def label_limit_message(
    breach: LabelLimitBreach, repository_name: str, *, renaming: str | None
) -> str:
    """Say that BREACH's label is too long, and how many UTF-8 bytes a worktree NAME of repository REPOSITORY_NAME may have.

    RENAMING is the label of the existing worktree to suggest renaming, or
    None for a NAME not yet given to one. When REPOSITORY_NAME alone fills
    the limit, no NAME fits, and the message says so instead.
    """
    room = breach.max_label_bytes - len(f"{repository_name}/".encode())
    if room < 1:
        return f"{breach}, and {repository_name}/ alone leaves no room for a name"
    if renaming is None:
        return f"{breach}, so give a name of at most {room} bytes"
    return f"{breach}, so give it a name of at most {room} bytes with: worktrees rename {renaming} NEW"
