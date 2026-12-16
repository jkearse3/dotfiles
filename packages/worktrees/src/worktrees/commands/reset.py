"""reset: move a worktree whose work is safe onto a new change on trunk()."""

from __future__ import annotations

from worktrees.operation import Operation, checkout_identity
from worktrees.refusals import refusal, unsaved_work_blocker
from worktrees.worktree import TRUNK, Worktree, read_status, revision_id, start_on_trunk


def reset_worktree(worktree: Worktree, operation: Operation) -> None:
    """Move WORKTREE's working copy to a new empty change on trunk().

    It refuses while the worktree has unsaved work. Unsaved work is any
    revision between trunk() and the working copy that no bookmark keeps, other
    than an empty, undescribed working copy; uncommitted edits count, since
    reading the worktree snapshots them. Bookmarked revisions stay in the
    repository. The worktree's surface is left alone.
    """
    destination = TRUNK
    if operation.noninteractive:
        identity = checkout_identity(worktree)
        destination = revision_id(worktree, TRUNK)
        operation.check_plan(
            worktree,
            identity,
            current=revision_id(worktree, "@"),
            destination=destination,
        )
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        operation.blockers.append("unsaved_work")
        operation.details["unsaved"] = [revision.change_id for revision in unsaved]
        raise refusal("reset", worktree, [unsaved_work_blocker(worktree, unsaved)])

    print(f"Reset {worktree.label}: move its working copy to a new change on {TRUNK}")
    if operation.dry_run:
        print("Dry run; nothing changed.")
        return
    start_on_trunk(worktree, destination)
    operation.effects["reset"] = True
