"""reset: move a worktree whose work is safe onto a new change on trunk()."""

from __future__ import annotations

from worktrees.refusals import refusal, unsaved_work_blocker
from worktrees.worktree import TRUNK, Worktree, read_status, start_on_trunk


def reset_worktree(worktree: Worktree, *, dry_run: bool) -> None:
    """Move WORKTREE's working copy to a new empty change on trunk().

    It refuses while the worktree has unsaved work. Unsaved work is any
    revision between trunk() and the working copy that no bookmark keeps, other
    than an empty, undescribed working copy; uncommitted edits count, since
    reading the worktree snapshots them. Bookmarked revisions stay in the
    repository. The worktree's surface is left alone.
    """
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        raise refusal("reset", worktree, [unsaved_work_blocker(worktree, unsaved)])

    print(f"Reset {worktree.label}: move its working copy to a new change on {TRUNK}")
    if dry_run:
        print("Dry run; nothing changed.")
        return
    start_on_trunk(worktree)
