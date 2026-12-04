"""Listing a case repository's state, to detect a review that changed it.

A listing holds every file outside `.git` and `.jj`, tracked, untracked, or
ignored, with its content hash, plus Git's HEAD and, for a jj repository, its
`@` commit.
"""

from __future__ import annotations

import hashlib
import os
import subprocess
from dataclasses import dataclass
from pathlib import Path
from typing import cast

from diff_review_eval.fixture_repos import isolated_jj_environment
from diff_review_eval.pr_repos import git_environment

_SKIPPED = frozenset({".git", ".jj"})


@dataclass(frozen=True)
class Listing:
    """A repository's files by relative path with SHA-256 hashes, HEAD, and jj @.

    `jj_working_copy` is None when the repository has no `.jj` directory.
    """

    files: dict[str, str]
    head: str
    jj_working_copy: str | None

    def to_json(self) -> dict[str, object]:
        return {
            "files": self.files,
            "head": self.head,
            "jj_working_copy": self.jj_working_copy,
        }

    @staticmethod
    def from_json(document: dict[str, object]) -> Listing:
        files = document["files"]
        head = document["head"]
        jj_working_copy = document["jj_working_copy"]
        if (
            not isinstance(files, dict)
            or not isinstance(head, str)
            or not (jj_working_copy is None or isinstance(jj_working_copy, str))
        ):
            raise ValueError("not a repository listing")
        return Listing(
            files={
                str(path): str(digest)
                for path, digest in cast("dict[object, object]", files).items()
            },
            head=head,
            jj_working_copy=jj_working_copy,
        )


def list_repository(path: Path, jj_config: Path) -> Listing:
    """Return PATH's listing; JJ_CONFIG is the configuration jj reads it with."""
    files: dict[str, str] = {}
    for directory, subdirectories, names in os.walk(path):
        if Path(directory) == path:
            subdirectories[:] = [d for d in subdirectories if d not in _SKIPPED]
            names = [name for name in names if name not in _SKIPPED]
        for name in names:
            file = Path(directory, name)
            files[file.relative_to(path).as_posix()] = _digest(file)

    head = subprocess.run(
        ["git", "rev-parse", "HEAD"],
        cwd=path,
        env=git_environment(),
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()

    jj_working_copy = None
    if (path / ".jj").exists():
        jj_log = subprocess.run(
            ["jj", "--ignore-working-copy", "log", "--no-graph", "-r", "@"]
            + ["-T", "commit_id"],
            cwd=path,
            env=isolated_jj_environment(jj_config),
            capture_output=True,
            text=True,
            check=False,
        )
        # A .jj directory a review created may not be a readable repository;
        # it still differs from every commit ID.
        jj_working_copy = (
            jj_log.stdout.strip() if jj_log.returncode == 0 else "unreadable"
        )
    return Listing(files=files, head=head, jj_working_copy=jj_working_copy)


def differences(before: Listing, after: Listing) -> list[str]:
    """Describe how AFTER differs from BEFORE, one entry per difference."""
    found = [f"added {path}" for path in sorted(after.files.keys() - before.files)]
    found += [f"removed {path}" for path in sorted(before.files.keys() - after.files)]
    found += [
        f"changed {path}"
        for path in sorted(before.files.keys() & after.files.keys())
        if before.files[path] != after.files[path]
    ]
    if before.head != after.head:
        found.append(f"HEAD moved from {before.head} to {after.head}")
    if before.jj_working_copy is None and after.jj_working_copy is not None:
        found.append("gained a .jj directory")
    elif before.jj_working_copy != after.jj_working_copy:
        found.append(
            f"@ moved from {before.jj_working_copy} to {after.jj_working_copy}"
        )
    return found


def _digest(file: Path) -> str:
    if file.is_symlink():
        return "symlink:" + os.readlink(file)
    if not file.is_file():
        return "special"
    hasher = hashlib.sha256()
    with file.open("rb") as stream:
        for block in iter(lambda: stream.read(1 << 20), b""):
            hasher.update(block)
    return hasher.hexdigest()
