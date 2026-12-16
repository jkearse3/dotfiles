"""Refusals of reset and remove: what blocks a worktree, with how to clear it."""

from __future__ import annotations

import shlex
from collections.abc import Sequence

from worktrees.messages import counted_noun
from worktrees.processes import Process
from worktrees.worktree import TRUNK, Revision, Worktree, WorktreeError


def refusal(
    command: str,
    worktree: Worktree,
    blockers: Sequence[str],
    *,
    retry_options: Sequence[str] = (),
) -> WorktreeError:
    """The error for COMMAND refusing WORKTREE for BLOCKERS.

    Each blocker is a reason with how to clear it.
    """
    retry = shlex.join(["worktrees", command, worktree.label, *retry_options])
    reasons = "\n".join(f"- {blocker}" for blocker in blockers)
    return WorktreeError(
        f"refusing to {command} {worktree.label}:\n{reasons}\nthen run again: {retry}"
    )


def processes_blocker(processes: Sequence[Process]) -> str:
    """Describe the PROCESSES running in a worktree's folder, with how to end them."""
    listing = "\n".join(
        f"    {process.pid}  {process.command}  {process.cwd}" for process in processes
    )
    pids = " ".join(str(process.pid) for process in processes)
    verb, them = ("is", "it") if len(processes) == 1 else ("are", "them")
    return (
        f"{counted_noun(len(processes), 'program')} {verb} running in its folder:\n{listing}\n"
        + f"  exit {them} or cd out of the folder; stop any left with: kill {pids}"
    )


def unsaved_work_blocker(worktree: Worktree, unsaved: Sequence[Revision]) -> str:
    """Describe WORKTREE's UNSAVED revisions, newest first.

    It gives the jj commands that keep or drop them. A bookmark on the newest
    revision keeps every unsaved revision, since each one beneath it is then
    under a bookmark too. The commands run jj in WORKTREE's own workspace, so
    they work from any directory, and so a jj configuration that makes other
    workspaces' working copies immutable does not refuse abandoning the
    worktree's.
    """
    revisions = "\n".join(f"    {_describe_revision(revision)}" for revision in unsaved)
    jj = f"jj -R {shlex.quote(str(worktree.path))}"
    change_ids = " ".join(revision.change_id for revision in unsaved)
    return (
        f"it has work that is not in {TRUNK} and not under a bookmark:\n{revisions}\n"
        + f"  keep it:  {jj} bookmark create NAME -r {unsaved[0].change_id}\n"
        + f"  drop it:  {jj} abandon {change_ids}"
    )


def _describe_revision(revision: Revision) -> str:
    summary = revision.summary if revision.summary != "" else "(no description)"
    return f"{revision.change_id} {summary}{' (empty)' if revision.is_empty else ''}"
