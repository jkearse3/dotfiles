"""Fetching PR cases into a cache shared across runs, and checking them out.

The cache holds one bare clone per project. A clone holds only the commits PR
cases need, each with its full tree and blobs and none of its history, and has
no remote, so asking it for any other object fails instead of fetching.
"""

from __future__ import annotations

import fcntl
import os
import subprocess
from collections.abc import Generator
from contextlib import contextmanager
from pathlib import Path

from diff_review_eval.cases import PrCase

GITHUB_URL_VARIABLE = "DIFF_REVIEW_EVAL_GITHUB_URL"


class FetchError(Exception):
    """A PR's commits could not be fetched or checked out."""


def default_cache() -> Path:
    """Return `$XDG_CACHE_HOME/diff-review-eval`, or `~/.cache/diff-review-eval`
    when `$XDG_CACHE_HOME` is unset, empty, or relative.

    The XDG Base Directory specification says to ignore a relative value.
    """
    root = Path(os.environ.get("XDG_CACHE_HOME", ""))
    base = root if root.is_absolute() else Path.home() / ".cache"
    return base / "diff-review-eval"


def clone_path(cache: Path, case: PrCase) -> Path:
    """Return the cached clone of CASE's project."""
    owner, name = case.repository.split("/", 1)
    return cache / owner / f"{name}.git"


def fetch_pr(case: PrCase, cache: Path) -> None:
    """Make CASE's merge base and head present in its project's cached clone.

    Fetches over HTTPS from github.com, or from `$DIFF_REVIEW_EVAL_GITHUB_URL`
    when set, only when either commit is missing. Concurrent callers on one
    project wait for each other.
    """
    clone = clone_path(cache, case)
    clone.parent.mkdir(parents=True, exist_ok=True)
    with _locked(clone.with_suffix(".lock")):
        if not (clone / "HEAD").exists():
            _ = _git(["init", "--quiet", "--bare", str(clone)], cache)
        commits = [case.merge_base, case.head]
        if all(_has_commit(clone, commit) for commit in commits):
            return
        base_url = os.environ.get(GITHUB_URL_VARIABLE, "https://github.com")
        url = f"{base_url.rstrip('/')}/{case.repository}.git"
        _ = _git(
            ["fetch", "--quiet", "--depth", "1", "--no-tags", url, *commits], clone
        )
        missing = [commit for commit in commits if not _has_commit(clone, commit)]
        if len(missing) > 0:
            raise FetchError(f"{case.id}: {url} did not provide {', '.join(missing)}")
        # A ref per commit keeps Git's garbage collection from pruning it.
        for commit in commits:
            _ = _git(["update-ref", f"refs/diff-review-eval/{commit}", commit], clone)


def prune_worktrees(case: PrCase, cache: Path) -> None:
    """Drop the clone's worktree entries whose directories no longer exist."""
    clone = clone_path(cache, case)
    with _locked(clone.with_suffix(".lock")):
        _ = _git(["worktree", "prune"], clone)


def add_worktree(case: PrCase, cache: Path, path: Path) -> None:
    """Check out CASE's head, detached, as a worktree of its clone at PATH."""
    clone = clone_path(cache, case)
    with _locked(clone.with_suffix(".lock")):
        _ = _git(
            ["worktree", "add", "--quiet", "--detach", str(path), case.head], clone
        )


def git_environment() -> dict[str, str]:
    """Return an environment in which git reads no user or system configuration.

    No URL rewrite, credential helper, or key prompt applies, and git never
    asks for input.
    """
    environment = {
        key: value for key, value in os.environ.items() if not key.startswith("GIT_")
    }
    environment["GIT_CONFIG_GLOBAL"] = os.devnull
    environment["GIT_CONFIG_NOSYSTEM"] = "1"
    environment["GIT_TERMINAL_PROMPT"] = "0"
    return environment


def _has_commit(clone: Path, commit: str) -> bool:
    return (
        subprocess.run(
            ["git", "cat-file", "-e", f"{commit}^{{commit}}"],
            cwd=clone,
            env=git_environment(),
            capture_output=True,
            check=False,
        ).returncode
        == 0
    )


def _git(arguments: list[str], cwd: Path) -> str:
    completed = subprocess.run(
        ["git", *arguments],
        cwd=cwd,
        env=git_environment(),
        capture_output=True,
        text=True,
        check=False,
    )
    if completed.returncode != 0:
        raise FetchError(
            f"git {' '.join(arguments)} failed in {cwd}: {completed.stderr.strip()}"
        )
    return completed.stdout


@contextmanager
def _locked(path: Path) -> Generator[None]:
    with path.open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(lock, fcntl.LOCK_UN)
