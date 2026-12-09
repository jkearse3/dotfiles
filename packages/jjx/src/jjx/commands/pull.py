"""Fetch, then rebase unpushed work onto the newest version of what it sits on."""

from __future__ import annotations

import argparse
import os
import sys
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

from .process import checked_bytes, run_status
from .revsets import decode_json_string, exact_string_pattern

UNPUSHED_ROOTS = "roots(((trunk()..@) & mutable()) ~ ::remote_bookmarks())"
"""The first unpushed change of each stack under @ that is not on trunk."""

PUSHED_MUTABLE = "mutable() & ::remote_bookmarks()"
"""Pushed commits not on trunk, including older versions of rewritten changes."""


class PullError(Exception):
    """A concise, user-facing pull failure."""


@dataclass(frozen=True)
class RemoteBookmark:
    """A bookmark on a Git remote, other than jj's own `git` pseudo-remote."""

    name: str
    remote: str

    @property
    def label(self) -> str:
        """Return the bookmark as jj prints it, such as `feature@origin`."""
        return f"{self.name}@{self.remote}"

    @property
    def revset(self) -> str:
        """Return a revset selecting this remote bookmark exactly."""
        return (
            f"remote_bookmarks({exact_string_pattern(self.name)}, "
            f"{exact_string_pattern(self.remote)})"
        )


@dataclass(frozen=True)
class Stack:
    """An unpushed stack, recorded before the fetch.

    ``root`` is the change ID of the stack's first unpushed commit, since a
    fetch that abandons commits a remote dropped rebases their descendants, and
    ``base`` is its parent's commit ID.
    ``branches`` is empty when the base is on trunk(); otherwise it holds the
    remote bookmarks the stack follows.
    """

    root: str
    base: str
    branches: tuple[RemoteBookmark, ...]


@dataclass(frozen=True)
class PushedTip:
    """A remote bookmark and the commit it pointed at before the fetch."""

    bookmark: RemoteBookmark
    commit: str


@dataclass(frozen=True)
class RewrittenStack:
    """An unpushed stack that rewrites pushed commits, recorded before the fetch.

    Some change in the stack, such as an amended commit of one's own pull
    request, has an older version that remote bookmarks still hold. ``root`` is
    as in Stack; ``pushed`` holds each of those bookmarks with its tip, and is
    never empty. The pull leaves such a stack in place, since moving it onto
    the bookmark would rebase it onto its own older version.
    """

    root: str
    pushed: tuple[PushedTip, ...]

    @property
    def labels(self) -> str:
        """Return the bookmarks holding the older versions, for messages."""
        return ", ".join(pushed.bookmark.label for pushed in self.pushed)


@dataclass(frozen=True)
class Move:
    """One rebase the pull performs: ROOT and its descendants onto DESTINATION."""

    root: str
    destination: str
    label: str


def _run(command: Sequence[str], *, cwd: Path | None = None) -> bytes:
    """Run COMMAND and return stdout, raising a user-facing error on failure."""
    return checked_bytes(command, error_type=PullError, cwd=cwd)


def _log(revset: str, template: str, *, cwd: Path | None = None) -> list[str]:
    """Render TEMPLATE, one line per revision in REVSET."""
    output = _run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "log",
            "--no-graph",
            "-r",
            revset,
            "-T",
            f'{template} ++ "\\n"',
        ],
        cwd=cwd,
    )
    return os.fsdecode(output).splitlines()


def _has_revisions(revset: str, *, cwd: Path | None = None) -> bool:
    """Return whether REVSET contains at least one revision."""
    return len(_log(revset, "commit_id", cwd=cwd)) != 0


def _commit(revset: str, *, cwd: Path | None = None) -> str | None:
    """Return the one commit ID REVSET selects, or None when it selects none."""
    commits = _log(revset, "commit_id", cwd=cwd)
    if len(commits) > 1:
        raise PullError(f"revset selects several commits: {revset}")
    return commits[0] if len(commits) == 1 else None


def _short(commit: str, *, cwd: Path | None = None) -> str:
    """Return the short change ID of COMMIT, for messages."""
    return _log(commit, "change_id.short()", cwd=cwd)[0]


def _short_change(change: str, *, cwd: Path | None = None) -> str:
    """Return the short form of CHANGE, for messages, even when it is divergent.

    A fetch makes a rewritten change divergent when it brings in a commit built
    on the change's older, pushed version.
    """
    return _log(f"change_id({change})", "change_id.short()", cwd=cwd)[0]


def _remote_bookmarks(revset: str, *, cwd: Path | None = None) -> list[RemoteBookmark]:
    """Return the remote bookmarks on the revisions in REVSET, without `@git`."""
    lines = _log(
        revset,
        'remote_bookmarks.map(|b| json(b.name()) ++ " " ++ json(b.remote()))'
        '.join("\\n")',
        cwd=cwd,
    )
    bookmarks: list[RemoteBookmark] = []
    for line in lines:
        if line == "":
            continue
        name, separator, remote = line.partition(" ")
        if separator == "":
            raise PullError("jj returned an invalid remote bookmark")
        bookmark = RemoteBookmark(
            decode_json_string(name, error_type=PullError, context="bookmark name"),
            decode_json_string(remote, error_type=PullError, context="remote name"),
        )
        if bookmark.remote != "git" and bookmark not in bookmarks:
            bookmarks.append(bookmark)
    return bookmarks


def find_stacks(*, cwd: Path | None = None) -> list[Stack | RewrittenStack]:
    """Record each unpushed stack under @ and what it sits on, before a fetch.

    A stack that rewrites pushed commits, where some change in it has an older
    version on a remote bookmark, is recorded with those bookmarks' tips.
    Otherwise a stack whose base is on trunk() follows trunk(). Otherwise its
    base is a pushed commit, and the stack follows the remote bookmarks pointing
    at that base, or, when none does, every remote bookmark that contains it.
    """
    pushed_versions = _pushed_versions(cwd=cwd)
    stacks: list[Stack | RewrittenStack] = []
    for root in _log(UNPUSHED_ROOTS, "change_id", cwd=cwd):
        rewritten = _rewritten_stack(root, pushed_versions, cwd=cwd)
        if rewritten is not None:
            stacks.append(rewritten)
            continue

        parents = _log(f"{root}-", "commit_id", cwd=cwd)
        if len(parents) != 1:
            raise PullError(
                f"{_short(root, cwd=cwd)} is a merge of several bases; rebase it by hand"
            )
        base = parents[0]
        if _has_revisions(f"{base} & ::trunk()", cwd=cwd):
            stacks.append(Stack(root, base, ()))
            continue
        branches = _remote_bookmarks(base, cwd=cwd)
        if len(branches) == 0:
            branches = _remote_bookmarks(f"remote_bookmarks() & {base}::", cwd=cwd)
        if len(branches) == 0:
            raise PullError(
                f"{_short(root, cwd=cwd)} sits on {_short(base, cwd=cwd)}, which is "
                "on neither trunk() nor a remote bookmark; rebase it by hand"
            )
        stacks.append(Stack(root, base, tuple(branches)))
    return stacks


def _pushed_versions(*, cwd: Path | None = None) -> dict[str, list[str]]:
    """Map the change ID of each pushed commit not on trunk to its commit IDs."""
    versions: dict[str, list[str]] = {}
    for line in _log(PUSHED_MUTABLE, 'change_id ++ " " ++ commit_id', cwd=cwd):
        change, _, commit = line.partition(" ")
        versions.setdefault(change, []).append(commit)
    return versions


def _rewritten_stack(
    root: str, pushed_versions: dict[str, list[str]], *, cwd: Path | None = None
) -> RewrittenStack | None:
    """Return ROOT's stack as a RewrittenStack, or None when it rewrites nothing.

    The stack is ROOT and its descendants, which a rebase of ROOT would move.
    None of them is pushed, so a pushed commit sharing a change ID with one of
    them is an older version of it.
    """
    older = [
        commit
        for change in _log(f"{root}::", "change_id", cwd=cwd)
        for commit in pushed_versions.get(change, [])
    ]
    if len(older) == 0:
        return None

    bookmarks = _remote_bookmarks(
        f"remote_bookmarks() & ({' | '.join(older)})::", cwd=cwd
    )
    pushed: list[PushedTip] = []
    for bookmark in bookmarks:
        tip = _commit(bookmark.revset, cwd=cwd)
        if tip is not None:
            pushed.append(PushedTip(bookmark, tip))
    return RewrittenStack(root, tuple(pushed)) if len(pushed) != 0 else None


def plan_moves(
    stacks: Sequence[Stack | RewrittenStack], *, cwd: Path | None = None
) -> list[Move]:
    """Decide, after a fetch, where each stack moves.

    A stack moves onto trunk(), or onto the one new tip of the branches it
    follows that still contains its base. Stacks already there, and stacks that
    rewrite pushed commits, are left out. Raises PullError, naming every stack
    it cannot place, when no branch a stack follows contains its base any more
    and the base is not on trunk(), when several of its branches contain the
    base at different tips, when a stack rewrites pushed commits whose
    bookmarks moved or were deleted, or when a stack's root has since been
    pushed.
    """
    moves: list[Move] = []
    problems: list[str] = []
    for stack in stacks:
        if isinstance(stack, RewrittenStack):
            moved = [
                pushed.bookmark.label
                for pushed in stack.pushed
                if _commit(pushed.bookmark.revset, cwd=cwd) != pushed.commit
            ]
            if len(moved) != 0:
                problems.append(
                    f"{_short_change(stack.root, cwd=cwd)} rewrites pushed commits "
                    f"of {', '.join(moved)}, which changed on the remote since; "
                    "rebase it by hand"
                )
            continue

        change = _short(stack.root, cwd=cwd)
        if _has_revisions(f"{stack.root} & ::remote_bookmarks()", cwd=cwd):
            problems.append(f"{change} is now on a remote bookmark; not rebasing it")
            continue
        if len(stack.branches) == 0:
            destination = _commit("trunk()", cwd=cwd)
            label = "trunk()"
        else:
            destination, label, problem = _branch_tip(stack, cwd=cwd)
            if problem is not None:
                problems.append(f"{change}: {problem}")
                continue
        if destination is None:
            problems.append(f"{change}: trunk() is missing")
            continue
        if destination != stack.base:
            moves.append(Move(stack.root, destination, label))
    if len(problems) != 0:
        raise PullError("; ".join(problems))
    return moves


def _branch_tip(
    stack: Stack, *, cwd: Path | None = None
) -> tuple[str | None, str, str | None]:
    """Return the new tip STACK's branches lead to, its label, and any problem."""
    tips: dict[str, list[str]] = {}
    for branch in stack.branches:
        tip = _commit(branch.revset, cwd=cwd)
        if tip is not None and _has_revisions(f"{stack.base} & ::{tip}", cwd=cwd):
            tips.setdefault(tip, []).append(branch.label)
    labels = ", ".join(branch.label for branch in stack.branches)
    if len(tips) == 1:
        tip, names = next(iter(tips.items()))
        return tip, ", ".join(names), None
    if len(tips) > 1:
        candidates = "; ".join(sorted(", ".join(names) for names in tips.values()))
        return (
            None,
            labels,
            (
                "several branches contain its base at different tips "
                f"({candidates}); "
                "rebase it by hand with jj rebase -s <change> -d <bookmark>"
            ),
        )
    if _has_revisions(f"{stack.base} & ::trunk()", cwd=cwd):
        return _commit("trunk()", cwd=cwd), "trunk()", None
    return (
        None,
        labels,
        (
            f"{labels} no longer contains its base, which is not on trunk(); "
            "rebase it by hand with jj rebase -s <change> -d <bookmark>"
        ),
    )


def followed_remotes(
    stacks: Sequence[Stack | RewrittenStack], *, cwd: Path | None = None
) -> list[str]:
    """Return the remotes the pull fetches from, recorded before the fetch.

    These are the remotes of the remote bookmarks on trunk() and of the
    bookmarks each stack follows or rewrites, so a trunk() or branch on a
    remote other than jj's default fetch remote, such as `main@upstream`, is
    brought up to date. Empty when trunk() and every stack are on no remote.
    """
    bookmarks = _remote_bookmarks("trunk()", cwd=cwd)
    for stack in stacks:
        if isinstance(stack, RewrittenStack):
            bookmarks.extend(pushed.bookmark for pushed in stack.pushed)
        else:
            bookmarks.extend(stack.branches)
    remotes: list[str] = []
    for bookmark in bookmarks:
        if bookmark.remote not in remotes:
            remotes.append(bookmark.remote)
    return remotes


def _fetch_command(remotes: Sequence[str]) -> list[str]:
    """Return the fetch of REMOTES, or of jj's default remotes when there are none."""
    command = ["jj", "git", "fetch"]
    for remote in remotes:
        command.extend(["--remote", exact_string_pattern(remote)])
    return command


def pull(*, cwd: Path | None = None) -> int:
    """Fetch, then rebase each unpushed stack under @ onto what it sits on.

    Fetches the remotes followed_remotes returns, or, when it returns none,
    the ones a plain `jj git fetch` fetches. Never rewrites a pushed commit,
    and leaves in place a stack that rewrites pushed commits. Fetches nothing
    and rebases nothing when a stack's base cannot be told; rebases nothing
    when, after the fetch, any stack cannot be placed. The fetch itself, as
    `jj git fetch` does, rebases local work off commits a remote dropped.
    Returns the exit status.
    """
    stacks = find_stacks(cwd=cwd)
    status = run_status(
        _fetch_command(followed_remotes(stacks, cwd=cwd)),
        error_type=PullError,
        cwd=cwd,
    )
    if status != 0:
        return status
    moves = plan_moves(stacks, cwd=cwd)
    for stack in stacks:
        if isinstance(stack, RewrittenStack):
            print(
                f"{_short_change(stack.root, cwd=cwd)} rewrites pushed commits of "
                f"{stack.labels}; leaving it in place",
                file=sys.stderr,
            )
    for move in moves:
        print(
            f"Rebasing {_short(move.root, cwd=cwd)} onto {move.label}", file=sys.stderr
        )
        status = run_status(
            [
                "jj",
                "rebase",
                "--skip-emptied",
                "-s",
                move.root,
                "-d",
                move.destination,
            ],
            error_type=PullError,
            cwd=cwd,
        )
        if status != 0:
            return status
    return 0


def create_parser(prog: str = "jjx pull") -> argparse.ArgumentParser:
    """Create the command-line argument parser, which takes no arguments."""
    return argparse.ArgumentParser(
        prog=prog,
        description=(
            "Fetch, then rebase the unpushed changes under @ onto the newest "
            "version of what they sit on: trunk(), or the remote bookmark they "
            "were built on. Fetches the remotes of trunk() and of the bookmarks "
            "the changes follow or rewrite, or jj's default remotes when there "
            "are none. Acts on the workspace in JJ_WORKSPACE_ROOT when set, as "
            "`jj util exec` sets it, else the current directory. Never rewrites "
            "pushed commits, and leaves in place changes that rewrite pushed "
            "commits. Stops, rebasing nothing, when the bookmark no longer "
            "contains their base and the base is not on trunk(), such as after "
            "a force-push, a squash-merge, or a deletion without merging, when "
            "several bookmarks contain their base at different tips, such as "
            "stacked pull requests, or when changes rewrite pushed commits "
            "whose bookmark has since changed on the remote."
        ),
    )


def workspace_root() -> Path | None:
    """Return the workspace to pull, or None for the current directory.

    `jj util exec` runs its command in the caller's directory but sets
    JJ_WORKSPACE_ROOT to the workspace jj selected, honoring -R, so an alias
    such as `jj -R <path> pull` pulls that workspace.
    """
    root = os.environ.get("JJ_WORKSPACE_ROOT", "")
    return Path(root) if root != "" else None


def main(arguments: Sequence[str] | None = None, *, prog: str = "jjx pull") -> int:
    """Run the command-line interface and return its exit status."""
    _ = create_parser(prog).parse_args(arguments)
    try:
        return pull(cwd=workspace_root())
    except PullError as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
