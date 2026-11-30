"""Worktrees: reusable jj workspaces under ``~/.worktrees``, and their state as jj reports it.

A worktree is a jj workspace that ``jjx workspace add --name NAME`` created at
``~/.worktrees/REPO/NAME``. jjx owns how REPO derives from the repository's
primary checkout, and ``jjx workspace path`` reports it, so this module never
repeats that rule. ``REPO/NAME`` is the worktree's label. Nothing is stored about
a worktree beyond the checkout itself: its state is read from jj each time.
"""

from __future__ import annotations

import os
import subprocess
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

# The revision a new worktree starts from, and a reset worktree moves onto,
# unless the caller names another.
TRUNK = "trunk()"


class WorktreeError(Exception):
    """A concise, user-facing failure about a worktree."""


class RepositoryNotFoundError(WorktreeError):
    """jjx could not find the jj repository a directory is in, so a bare worktree NAME has no REPO."""


@dataclass(frozen=True)
class Worktree:
    """A worktree's label, ``REPO/NAME``, and its checkout's root directory."""

    label: str
    path: Path


def worktrees_root() -> Path:
    """Return the directory every worktree lives under, ``~/.worktrees``."""
    return Path.home() / ".worktrees"


def discover_worktrees() -> list[Worktree]:
    """Return every worktree under ``~/.worktrees``, sorted by label.

    A directory holding a ``.jj`` directory is a worktree; directories inside a
    worktree are not searched. A missing ``~/.worktrees`` has no worktrees.
    """
    root = worktrees_root()
    worktrees: list[Worktree] = []
    for directory, subdirectories, _ in os.walk(root):
        if ".jj" in subdirectories:
            path = Path(directory)
            worktrees.append(Worktree(label=path.relative_to(root).as_posix(), path=path))
            subdirectories.clear()
    return sorted(worktrees, key=lambda worktree: worktree.label)


def resolve_worktree(reference: str, cwd: Path) -> Worktree:
    """Return the existing worktree REFERENCE names.

    REFERENCE is ``REPO/NAME``, or a bare NAME in the repository CWD is in.
    Raises WorktreeError when it names no existing worktree or, for a bare NAME, when
    CWD is outside a jj repository.
    """
    parts = reference.split("/")
    if any(part in ("", ".", "..") for part in parts):
        raise WorktreeError(f"invalid worktree {reference!r}: give NAME or REPO/NAME")

    if len(parts) == 1:
        try:
            label = f"{repository_label(cwd)}/{reference}"
        except RepositoryNotFoundError as error:
            raise WorktreeError(f"{error}; outside a repository, give REPO/NAME") from None
    else:
        label = reference
    path = worktrees_root() / label
    if not (path / ".jj").is_dir():
        raise WorktreeError(f"no worktree {label}; create it with: worktrees new NAME")
    return Worktree(label=label, path=path)


def create_worktree(name: str, base: str, cwd: Path) -> Worktree:
    """Create worktree NAME of the repository CWD is in, its working copy a new change on BASE.

    jjx makes the checkout at ``~/.worktrees/REPO/NAME`` and prepares it as
    it prepares a new Git worktree. Its progress goes to stderr. Raises
    WorktreeError for an invalid NAME, CWD outside a jj repository, a
    worktree NAME that already exists, or a jjx failure such as a BASE that
    is not one revision.
    """
    if name in ("", ".", "..") or name.startswith("-") or "/" in name:
        raise WorktreeError("the name must be one path component that does not start with -")

    try:
        label = f"{repository_label(cwd)}/{name}"
    except RepositoryNotFoundError as error:
        raise WorktreeError(f"{error}; run worktrees new inside the repository the worktree belongs to") from None
    if (worktrees_root() / label / ".jj").is_dir():
        raise WorktreeError(f"{label} already exists; open it with: worktrees open {label}")

    # The = form keeps a BASE that starts with - from parsing as an option. jjx
    # runs in CWD so a BASE such as @ means the caller's workspace's revision.
    # Its stdout, the new root with symlinks resolved, is not needed: the label
    # already names where it goes.
    command = ["jjx", "workspace", "add", "--name", name, f"--revision={base}"]
    result = _run(command, cwd=cwd, stderr=None)
    if result.returncode != 0:
        raise WorktreeError("jjx workspace add failed; see its output above")
    return Worktree(label=label, path=worktrees_root() / label)


def repository_label(cwd: Path) -> str:
    """Return REPO for the jj repository CWD is in, as ``jjx workspace path`` reports it.

    Raises RepositoryNotFoundError, with jjx's message, when CWD is outside a
    jj repository, and WorktreeError when jjx cannot run or puts the
    repository's workspaces outside ``~/.worktrees``.
    """
    result = _run(["jjx", "workspace", "path"], cwd=cwd)
    if result.returncode != 0:
        message = result.stderr.strip().removeprefix("error: ")
        raise RepositoryNotFoundError(f"could not find this repository's worktrees: {message}")

    folder = Path(result.stdout.removesuffix("\n"))
    try:
        return folder.relative_to(worktrees_root()).as_posix()
    except ValueError:
        raise WorktreeError(f"jjx puts this repository's workspaces in {folder}, outside {worktrees_root()}") from None


@dataclass(frozen=True)
class Revision:
    """One revision between trunk() and a worktree's working copy."""

    change_id: str
    is_working_copy: bool
    is_empty: bool
    is_described: bool
    # Whether a local bookmark points at this revision or one of its descendants.
    is_bookmarked: bool
    bookmarks: tuple[str, ...]
    summary: str


@dataclass(frozen=True)
class WorktreeStatus:
    """A worktree's revisions from trunk() to its working copy, newest first.

    Empty when the working copy is itself in trunk().
    """

    revisions: tuple[Revision, ...]

    @property
    def is_free(self) -> bool:
        """Whether the worktree holds no task: at most an empty, undescribed working copy on trunk()."""
        return all(_is_placeholder(revision) for revision in self.revisions)

    @property
    def unsaved(self) -> tuple[Revision, ...]:
        """The revisions resetting the worktree could orphan: not in trunk() and under no bookmark.

        An empty, undescribed working copy holds nothing, so it never counts.
        """
        return tuple(
            revision
            for revision in self.revisions
            if not revision.is_bookmarked and not _is_placeholder(revision)
        )

    @property
    def task(self) -> str:
        """What the worktree is working on: its newest bookmark, else its newest description's first line, else empty."""
        for revision in self.revisions:
            if len(revision.bookmarks) > 0:
                return revision.bookmarks[0]
        for revision in self.revisions:
            if revision.summary != "":
                return revision.summary
        return ""


def _is_placeholder(revision: Revision) -> bool:
    return revision.is_working_copy and revision.is_empty and not revision.is_described


# One record per revision, fields split by the ASCII unit separator and records
# by the record separator, so a description's first line cannot break them.
_FIELD = "\x1f"
_RECORD = "\x1e"
_STATUS_TEMPLATE = (
    'change_id.shortest(8) ++ "\\x1f"'
    ' ++ if(current_working_copy, "1", "0") ++ "\\x1f"'
    ' ++ if(empty, "1", "0") ++ "\\x1f"'
    ' ++ if(description, "1", "0") ++ "\\x1f"'
    ' ++ if(self.contained_in("::bookmarks()"), "1", "0") ++ "\\x1f"'
    ' ++ local_bookmarks.map(|b| b.name()).join(",") ++ "\\x1f"'
    ' ++ description.first_line() ++ "\\x1e"'
)


def read_status(worktree: Worktree) -> WorktreeStatus:
    """Return WORKTREE's state, first snapshotting its working copy so unrecorded edits count.

    Raises WorktreeError when jj fails, such as for a stale working copy, with
    jj's message.
    """
    result = _jj(worktree, "log", "--no-graph", "-r", f"{TRUNK}..@", "-T", _STATUS_TEMPLATE)
    revisions: list[Revision] = []
    for record in result.split(_RECORD)[:-1]:
        change_id, working_copy, empty, described, bookmarked, bookmarks, summary = record.split(_FIELD)
        revisions.append(
            Revision(
                change_id=change_id,
                is_working_copy=working_copy == "1",
                is_empty=empty == "1",
                is_described=described == "1",
                is_bookmarked=bookmarked == "1",
                bookmarks=tuple(name for name in bookmarks.split(",") if name != ""),
                summary=summary,
            )
        )
    return WorktreeStatus(revisions=tuple(revisions))


def start_on_trunk(worktree: Worktree) -> None:
    """Move WORKTREE's working copy to a new empty change on trunk().

    jj abandons the old working copy when it was empty and undescribed; other
    revisions stay in the repository. Raises WorktreeError when jj fails.
    """
    _ = _jj(worktree, "new", TRUNK)


def delete_checkout(worktree: Worktree, *, dry_run: bool) -> None:
    """Delete WORKTREE's checkout with ``jjx workspace remove``, which first snapshots its working copy.

    The worktree's revisions stay in the repository; ignored files in the
    checkout are deleted with it. jjx refuses anything that is not a
    workspace ``jj workspace add`` created. With DRY_RUN, jjx only checks
    that. jjx's and jj's messages go to stderr. Raises WorktreeError when jjx
    fails.
    """
    command = ["jjx", "workspace", "remove", *(["--dry-run"] if dry_run else []), "--", os.fspath(worktree.path)]
    # jjx's stdout repeats what the caller reports, so it is captured and dropped.
    result = _run(command, cwd=worktree.path.parent, stderr=None)
    if result.returncode != 0:
        raise WorktreeError("jjx workspace remove failed; see its output above")


def _jj(worktree: Worktree, *arguments: str) -> str:
    result = _run(["jj", "--color=never", *arguments], cwd=worktree.path)
    if result.returncode != 0:
        message = result.stderr.strip()
        if message == "":
            message = f"jj exited with {result.returncode}"
        raise WorktreeError(f"{worktree.label}: {message}")
    return result.stdout


def _run(
    command: Sequence[str], *, cwd: Path, stderr: int | None = subprocess.PIPE
) -> subprocess.CompletedProcess[str]:
    """Run COMMAND in CWD capturing stdout, and stderr unless STDERR is None."""
    try:
        return subprocess.run(command, cwd=cwd, check=False, stdout=subprocess.PIPE, stderr=stderr, text=True)
    except OSError as error:
        raise WorktreeError(f"could not run {command[0]}: {error}") from error
