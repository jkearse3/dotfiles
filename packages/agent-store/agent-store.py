#!/usr/bin/env python3
"""Locate and prepare the ignored `.agent/<name>` directory where agent tools
keep local, per-repository state such as implement run records, and reserve new
dated entries in it.

Every Git worktree and jj workspace of a repository shares one store, kept in
the main checkout: Git's main worktree, or jj's `default` workspace. The target
repository always comes from --workspace, never from the caller's working
directory.
"""

from __future__ import annotations

import os
import re
import subprocess
import sys
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path
from typing import Literal


USAGE = """\
usage: agent-store root --workspace <absolute-workspace>
       agent-store dir --workspace <absolute-workspace> <name>
       agent-store new --workspace <absolute-workspace> [--dir] <name> <slug>

root  Print the main checkout whose .agent directory the workspace shares.
dir   Create .agent/<name> there if needed, ensure it is untracked and ignores
      everything it holds, and print its absolute path. <name> is lowercase
      letters, digits, and hyphens.
new   Prepare .agent/<name> as dir does, then create an empty entry named
      <YYYY-MM-DD-HHMMSS>-<slug>.md in it, or a directory without the .md
      suffix with --dir, and print its absolute path. The slug is lowercased
      and every run of characters other than letters and digits becomes one
      hyphen; it must keep at least one letter or digit. When the name is
      taken, -2, -3, and so on are appended to the slug.

Exit status: 0 on success, 1 on failure, 2 on a usage error, 3 when several
jj workspaces exist and none is named default.
"""
FAILURE_STATUS = 1
USAGE_STATUS = 2
AMBIGUOUS_STATUS = 3
STORE_NAME = re.compile(r"[a-z0-9]+(-[a-z0-9]+)*")
TIMESTAMP = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}")
# jj warns on stderr when the store does not exist yet, which is the normal
# first run.
JJ_MISSING_PATH_WARNING = "Warning: No matching entries for paths:"


class StoreError(Exception):
    """A user-facing failure, reported as `agent-store: <message>`."""

    status: int

    def __init__(self, message: str, status: int = FAILURE_STATUS) -> None:
        super().__init__(message)
        self.status = status


EntryKind = Literal["file", "dir"]


@dataclass(frozen=True)
class Entry:
    """A dated entry `new` reserves: a file or directory with a normalized,
    non-empty slug."""

    kind: EntryKind
    slug: str


@dataclass(frozen=True)
class Request:
    """A validated command line: `root` has no store name, `dir` has a name,
    and `new` has a name and an entry."""

    workspace: str
    name: str | None
    entry: Entry | None


def main() -> int:
    request = parse_arguments(sys.argv[1:])
    if request is None:
        _ = sys.stderr.write(USAGE)
        return USAGE_STATUS

    try:
        print(run(request))
    except StoreError as error:
        print(f"agent-store: {error}", file=sys.stderr)
        return error.status
    return 0


def parse_arguments(arguments: list[str]) -> Request | None:
    """Validates the whole command line before any repository discovery, so
    malformed input fails with a usage error. Returns None on a usage error."""
    if (
        len(arguments) < 3
        or arguments[0] not in ("root", "dir", "new")
        or arguments[1] != "--workspace"
    ):
        return None
    command, workspace, operands = arguments[0], arguments[2], arguments[3:]

    name: str | None = None
    entry: Entry | None = None
    if command == "dir":
        if len(operands) != 1:
            return None
        name = operands[0]
    elif command == "new":
        kind: EntryKind = "file"
        if operands[:1] == ["--dir"]:
            kind, operands = "dir", operands[1:]
        if len(operands) != 2:
            return None
        name = operands[0]
        entry = Entry(kind=kind, slug=normalize_slug(operands[1]))
        if entry.slug == "":
            return None
    elif len(operands) != 0:
        return None

    if name is not None and STORE_NAME.fullmatch(name) is None:
        return None
    if not workspace.startswith("/"):
        return None
    return Request(workspace=workspace, name=name, entry=entry)


def normalize_slug(slug: str) -> str:
    """Returns the slug lowercased, with each run of characters other than ASCII
    letters and digits collapsed to one hyphen and no hyphen at either end."""
    return re.sub(r"[^A-Za-z0-9]+", "-", slug).lower().strip("-")


def run(request: Request) -> Path:
    """Carries out a validated request and returns the path to print."""
    if not os.path.isdir(request.workspace):
        raise StoreError(f"workspace is not a directory: {request.workspace}")
    root = resolve_root(Path(request.workspace).resolve())
    if request.name is None:
        return root

    relative = f".agent/{request.name}"
    require_untracked(root, relative)
    ensure_ignored(root, relative)
    if request.entry is None:
        return root / relative
    return reserve_entry(root / relative, request.entry)


def resolve_root(workspace: Path) -> Path:
    """Returns the main checkout for an existing absolute workspace directory."""
    # Git lists its main worktree first, so linked worktrees share the main
    # checkout's store instead of creating separate stores.
    if (
        output(
            ["git", "-C", str(workspace), "rev-parse", "--is-inside-work-tree"],
            quiet=True,
        )
        == "true"
    ):
        worktrees = output(
            ["git", "-C", str(workspace), "worktree", "list", "--porcelain", "-z"],
            quiet=False,
        )
        for field in [] if worktrees is None else worktrees.split("\0"):
            if field.startswith("worktree "):
                return Path(field.removeprefix("worktree "))
        raise StoreError("Git did not report a main worktree")

    jj = ["jj", "--ignore-working-copy", "-R", str(workspace), "workspace"]
    current_root = output([*jj, "root"], quiet=True)
    if current_root is None:
        raise StoreError("not inside a Git worktree or jj workspace", USAGE_STATUS)

    default_root = output([*jj, "root", "--name", "default"], quiet=True)
    if default_root is not None:
        return Path(default_root)

    workspace_names = output([*jj, "list", "-T", 'name ++ "\\n"'], quiet=True)
    if workspace_names is None:
        raise StoreError("could not list jj workspaces")
    if workspace_names != "" and len(workspace_names.split("\n")) == 1:
        return Path(current_root)
    raise StoreError(
        "multiple jj workspaces exist without a default; choose a canonical workspace",
        AMBIGUOUS_STATUS,
    )


def require_untracked(root: Path, relative: str) -> None:
    """Fails unless nothing under the root-relative path is tracked.

    The jj check reads the last recorded tree without snapshotting: the root may
    be another workspace whose working copy belongs to that workspace, and a
    file never snapshotted is not tracked. The fileset is root-relative because
    jj resolves a bare relative path against the caller's cwd rather than -R.
    """
    if succeeds(
        ["git", "-C", str(root), "rev-parse", "--is-inside-work-tree"], quiet=True
    ):
        tracked_files = output(
            ["git", "-C", str(root), "ls-files", "--", relative], quiet=False
        )
        if tracked_files is None:
            raise StoreError(f"could not inspect Git tracking for {relative}")
    else:
        try:
            result = subprocess.run(
                [
                    "jj",
                    "--ignore-working-copy",
                    "-R",
                    str(root),
                    "file",
                    "list",
                    f'root:"{relative}"',
                ],
                capture_output=True,
                text=True,
                check=False,
            )
        except FileNotFoundError:
            # Neither Git nor jj can see the path, so nothing tracks it.
            return
        if result.returncode != 0:
            _ = sys.stderr.write(result.stderr)
            raise StoreError(f"could not inspect jj tracking for {relative}")
        for line in result.stderr.splitlines(keepends=True):
            if not line.startswith(JJ_MISSING_PATH_WARNING):
                _ = sys.stderr.write(line)
        tracked_files = result.stdout.rstrip("\n")

    if tracked_files != "":
        raise StoreError(f"{relative} must be entirely untracked")


def ensure_ignored(root: Path, relative: str) -> None:
    """Creates the store directory and an ignore file that ignores everything in
    it. An existing .gitignore is accepted when every non-empty, non-comment
    line is '*', so stored files always remain local."""
    store = root / relative
    ignore = store / ".gitignore"

    try:
        store.mkdir(parents=True, exist_ok=True)
        if not ignore.exists():
            _ = ignore.write_bytes(b"*\n")
        elif not ignore.is_file():
            raise StoreError(f"{ignore} must be a regular file ignoring '*'")
        elif not ignores_everything(ignore.read_bytes()):
            raise StoreError(f"{ignore} must ignore everything with '*'")
    except OSError as error:
        raise StoreError(f"could not prepare {store}: {error.strerror}") from error

    if succeeds(
        ["git", "-C", str(root), "rev-parse", "--is-inside-work-tree"], quiet=True
    ) and not succeeds(
        ["git", "-C", str(root), "check-ignore", "-q", f"{relative}/.gitignore"],
        quiet=False,
    ):
        raise StoreError(f"{relative} is not ignored")


def ignores_everything(ignore_file: bytes) -> bool:
    patterns = [
        line
        for line in ignore_file.split(b"\n")
        if line != b"" and not line.startswith(b"#")
    ]
    return len(patterns) != 0 and all(pattern == b"*" for pattern in patterns)


def reserve_entry(store: Path, entry: Entry) -> Path:
    """Creates a new empty file, or a directory when kind is dir, named
    <timestamp>-<slug> in the store and returns its path.

    Only a taken name moves on to the next suffix; any other failure, such as
    an unwritable store, would fail the same way for every suffix, so it stops
    with the error. AGENT_STORE_TIMESTAMP pins the timestamp so tests can force
    collisions.
    """
    timestamp = os.environ.get("AGENT_STORE_TIMESTAMP", "")
    if timestamp == "":
        timestamp = datetime.now().strftime("%Y-%m-%d-%H%M%S")
    if TIMESTAMP.fullmatch(timestamp) is None:
        raise StoreError("invalid timestamp")
    base = f"{store}/{timestamp}-{entry.slug}"

    suffix = 1
    while True:
        path = Path(base if suffix == 1 else f"{base}-{suffix}")
        try:
            if entry.kind == "dir":
                path.mkdir()
            else:
                path = path.with_name(f"{path.name}.md")
                # Exclusive creation, so two callers never reserve the same entry.
                with path.open("x"):
                    pass
            return path
        except OSError as error:
            if not path.exists():
                raise StoreError(
                    f"could not reserve {path}: {error.strerror}"
                ) from error
        suffix += 1


def output(command: list[str], *, quiet: bool) -> str | None:
    """Returns the command's stdout without trailing newlines, or None when it
    fails or is not installed. Its stderr passes through unless quiet."""
    try:
        result = subprocess.run(
            command,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL if quiet else None,
            text=True,
            check=False,
        )
    except FileNotFoundError:
        return None
    if result.returncode != 0:
        return None
    return result.stdout.rstrip("\n")


def succeeds(command: list[str], *, quiet: bool) -> bool:
    """Reports whether the command exits 0; a missing command does not."""
    try:
        return (
            subprocess.run(
                command,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL if quiet else None,
                check=False,
            ).returncode
            == 0
        )
    except FileNotFoundError:
        return False


if __name__ == "__main__":
    sys.exit(main())
