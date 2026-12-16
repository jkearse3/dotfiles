"""Worktrees: a repository's reusable jj workspaces, and their state as jj reports it.

A worktree is any jj workspace of a repository other than its main checkout,
wherever its folder is. Its label is ``REPO/NAME``: REPO is the name its
repository is registered under (see ``worktrees.registry``), and NAME is the
jj workspace name. Registered repository names and names this tool creates
are single path components. Existing jj workspace names can include slashes,
so only the first slash separates REPO from NAME.

Folders keep jjx's path-based layout: ``new`` creates a worktree with ``jjx
workspace add --name NAME``, which puts it at ``~/.worktrees/<path>/NAME``,
where jjx derives ``<path>`` from the main checkout's path and ``jjx
workspace path`` reports it, so this module never repeats that rule. Before
labels used registry names, that ``<path>`` was REPO; ``repo migrate`` still
reads it to find sessions under those path-based labels. The
folder is named once, at creation: ``rename`` changes only the jj workspace
name, so a renamed worktree's folder keeps its old name. Nothing is stored
about a worktree beyond the checkout itself: its state is read from jj each
time.
"""

from __future__ import annotations

import os
import shlex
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
    """jjx could not find the jj repository a directory is in.

    A bare worktree NAME then has no REPO.
    """


@dataclass(frozen=True)
class Worktree:
    """A worktree's label, ``REPO/NAME``, and its checkout's root directory."""

    label: str
    path: Path

    @property
    def name(self) -> str:
        """NAME, the jj workspace name."""
        return self.label.split("/", 1)[1]

    @property
    def repository_name(self) -> str:
        """REPO, the name the worktree's repository is registered under."""
        return self.label.split("/", 1)[0]


def worktrees_root() -> Path:
    """Return the directory new worktrees are created under, ``~/.worktrees``."""
    return Path.home() / ".worktrees"


@dataclass(frozen=True)
class Repository:
    """A registered jj repository: its name and its main checkout's path.

    The name is REPO in its worktrees' labels. CHECKOUT is the path the
    registry gives, with ``~`` expanded; its folder may no longer exist.
    """

    name: str
    checkout: Path


def registered_repository_at(
    checkout: Path, registered: Sequence[Repository]
) -> Repository | None:
    """Return the repository in REGISTERED whose main checkout is the folder CHECKOUT.

    Returns None when no repository in REGISTERED has that main checkout.
    """
    return next(
        (
            repository
            for repository in registered
            if is_same_folder(repository.checkout, checkout)
        ),
        None,
    )


def follows_name_rule(name: str) -> bool:
    """Whether NAME can name a worktree or a registered repository.

    Such a name is one path component that does not start with -.
    """
    return name not in ("", ".", "..") and not name.startswith("-") and "/" not in name


def main_checkout(cwd: Path) -> Path:
    """Return the resolved root of the main checkout of the jj repository CWD is in.

    A workspace ``jj workspace add`` created holds a ``.jj/repo`` file giving
    the path, relative to its ``.jj`` folder, of the main checkout's
    ``.jj/repo`` directory; the main checkout holds that directory itself.
    Raises RepositoryNotFoundError, with jj's message, when CWD is outside a jj
    repository.
    """
    result = _run(["jj", "--ignore-working-copy", "workspace", "root"], cwd=cwd)
    if result.returncode != 0:
        message = result.stderr.strip().removeprefix("Error: ")
        raise RepositoryNotFoundError(f"{cwd} is not in a jj repository: {message}")

    root = Path(result.stdout.removesuffix("\n"))
    store = root / ".jj" / "repo"
    if store.is_file():
        try:
            store = root / ".jj" / store.read_text().removesuffix("\n")
        except OSError as error:
            raise WorktreeError(f"could not read {store}: {error}") from error
    return store.resolve().parent.parent


def path_based_repository_label(cwd: Path) -> str:
    """Return the path-based REPO of the jj repository CWD is in.

    That REPO labelled worktrees before registry names. It is the folder
    ``jjx workspace path`` reports, relative to ``~/.worktrees``, such as
    ``projects/x`` for ``~/projects/x``; jjx puts the repository's worktrees
    there. Raises RepositoryNotFoundError, with jjx's message, when CWD is
    outside a jj repository, and WorktreeError when jjx cannot run or puts the
    repository's workspaces outside ``~/.worktrees``.
    """
    result = _run(["jjx", "workspace", "path"], cwd=cwd)
    if result.returncode != 0:
        message = result.stderr.strip().removeprefix("error: ")
        raise RepositoryNotFoundError(
            f"could not find this repository's worktrees: {message}"
        )

    folder = Path(result.stdout.removesuffix("\n"))
    try:
        return folder.relative_to(worktrees_root()).as_posix()
    except ValueError:
        raise WorktreeError(
            f"jjx puts this repository's workspaces in {folder}, outside {worktrees_root()}"
        ) from None


@dataclass(frozen=True)
class UnreadableRepository:
    """A registered repository whose worktrees could not be found, and why."""

    repository: Repository
    reason: str


@dataclass(frozen=True)
class Inventory:
    """The worktrees of the repositories asked about, sorted by label.

    It also holds the repositories that could not be read.
    """

    worktrees: tuple[Worktree, ...]
    unreadable: tuple[UnreadableRepository, ...]


def discover_worktrees(repositories: Sequence[Repository]) -> Inventory:
    """Return the worktrees of REPOSITORIES.

    A repository that cannot be read, such as a checkout that no longer
    exists, is reported in ``unreadable`` and the others are still read.
    """
    worktrees: dict[str, Worktree] = {}
    unreadable: list[UnreadableRepository] = []
    for repository in repositories:
        try:
            found = repository_worktrees(repository)
        except WorktreeError as error:
            unreadable.append(
                UnreadableRepository(repository=repository, reason=str(error))
            )
            continue
        for worktree in found:
            _ = worktrees.setdefault(worktree.label, worktree)
    return Inventory(
        worktrees=tuple(
            sorted(worktrees.values(), key=lambda worktree: worktree.label)
        ),
        unreadable=tuple(unreadable),
    )


def repository_worktrees(repository: Repository) -> list[Worktree]:
    """Return REPOSITORY's worktrees, labelled with its name, in jj's order.

    A worktree is a workspace other than the main checkout whose folder still
    holds it; a workspace jj records no folder for, or whose folder is gone,
    is left out, since it cannot be opened. No working copy is snapshotted.
    Raises WorktreeError when the checkout is missing or holds no jj
    workspace, or when jj fails.
    """
    checkout = repository.checkout
    if not checkout.is_dir():
        raise WorktreeError("it does not exist")
    if not (checkout / ".jj").is_dir():
        raise WorktreeError("it is not a jj repository")

    return [
        Worktree(label=f"{repository.name}/{name}", path=root)
        for name, root in _workspaces(checkout)
        if root is not None and _holds_added_workspace(root)
    ]


def _holds_added_workspace(root: Path) -> bool:
    """Whether ROOT holds a workspace ``jj workspace add`` created.

    Such a workspace's ``.jj/repo`` is a file, not the store itself.
    """
    return (root / ".jj" / "repo").is_file()


def _workspaces(cwd: Path) -> list[tuple[str, Path | None]]:
    """Return each workspace of the repository CWD is in with its recorded root.

    The root is the one jj records for the workspace, None when it records
    none.
    """
    result = _run(
        [
            "jj",
            "--ignore-working-copy",
            "workspace",
            "list",
            "-T",
            'name ++ "\\0" ++ if(root, root) ++ "\\0"',
        ],
        cwd=cwd,
    )
    if result.returncode != 0:
        raise WorktreeError(f"jj workspace list failed: {result.stderr.strip()}")
    fields = result.stdout.split("\0")
    return [
        (name, Path(root) if root != "" else None)
        for name, root in zip(fields[0:-1:2], fields[1::2])
    ]


def is_same_folder(first: Path, second: Path) -> bool:
    """Whether FIRST and SECOND name the same folder once symlinks resolve.

    Either may be missing.
    """
    return os.path.realpath(first) == os.path.realpath(second)


def display_path(path: Path) -> str:
    """Return PATH with the home directory spelled ``~``.

    That is how the registry and messages show it.
    """
    # Resolved paths, such as jj reports, spell the home directory with its
    # symlinks resolved.
    for home in (Path.home(), Path.home().resolve()):
        if path == home:
            return "~"
        if path.is_relative_to(home):
            return f"~/{path.relative_to(home).as_posix()}"
    return str(path)


class UnregisteredRepositoryError(WorktreeError):
    """The repository the command runs in is not registered.

    Its worktrees are therefore not managed.
    """

    def __init__(self, checkout: Path) -> None:
        super().__init__(
            f"{display_path(checkout)} is not registered, so its worktrees are not managed; "
            + "register it with: worktrees repo add"
        )


class WorktreeNotFoundError(WorktreeError):
    """The requested label no longer resolves in the inventory."""


def resolve_worktree(
    reference: str, cwd: Path, inventory: Inventory, registered: Sequence[Repository]
) -> Worktree:
    """Return the worktree in INVENTORY that REFERENCE names.

    REFERENCE is ``REPO/NAME``, or a bare NAME in the repository CWD is in.
    REGISTERED holds the registered repositories, which INVENTORY was read
    from. Raises UnregisteredRepositoryError for a bare NAME in a repository
    not in REGISTERED, and WorktreeError when REFERENCE names no worktree in
    INVENTORY or, for a bare NAME, when CWD is outside a jj repository.
    """
    parts = reference.split("/")
    if any(part in ("", ".", "..") for part in parts):
        raise WorktreeError(f"invalid worktree {reference!r}: give NAME or REPO/NAME")

    if len(parts) == 1:
        try:
            checkout = main_checkout(cwd)
        except RepositoryNotFoundError as error:
            raise WorktreeError(
                f"{error}; outside a repository, give REPO/NAME"
            ) from None
        repository = registered_repository_at(checkout, registered)
        if repository is None:
            raise UnregisteredRepositoryError(checkout)
        label = f"{repository.name}/{reference}"
    else:
        label = reference
    for worktree in inventory.worktrees:
        if worktree.label == label:
            return worktree
    raise WorktreeNotFoundError(
        f"no worktree {label}; create it with: worktrees new NAME"
    )


def check_worktree_name(name: str) -> None:
    """Raise WorktreeError unless NAME can name a new worktree.

    Such a name is one path component that does not start with -.
    """
    if not follows_name_rule(name):
        raise WorktreeError(
            "the name must be one path component that does not start with -"
        )


class CreationError(WorktreeError):
    """jjx failed after it may have added a workspace."""

    def __init__(self, message: str, observed: Worktree | None) -> None:
        super().__init__(message)
        self.observed = observed


def create_worktree(
    name: str, base: str, cwd: Path, repository: Repository
) -> Worktree:
    """Create worktree NAME of REPOSITORY, which CWD is in.

    Its working copy is a new change on BASE. jjx makes the checkout in its
    path-based folder, ``~/.worktrees/<path>/NAME``, and prepares it as it
    prepares a new Git worktree; the worktree returned has the root jjx
    reports, with symlinks resolved. Its progress goes to stderr. Raises
    WorktreeError for an invalid NAME, a workspace NAME the repository already
    has, wherever its folder is, or a jjx failure such as a BASE that is not
    one revision. When jj still records workspace NAME but no folder holds it,
    the error gives the commands that clear it.
    """
    check_worktree_name(name)
    check_name_unused(name, cwd, repository)

    # The = form keeps a BASE that starts with - from parsing as an option. jjx
    # runs in CWD so a BASE such as @ means the caller's workspace's revision.
    command = ["jjx", "workspace", "add", "--name", name, f"--revision={base}"]
    result = _run(command, cwd=cwd, stderr=None)
    root = result.stdout.removesuffix("\n")
    if result.returncode != 0 or root == "":
        message = (
            "jjx workspace add failed; see its output above"
            if result.returncode != 0
            else "jjx workspace add did not report the worktree's folder"
        )
        try:
            observed = next(
                (w for w in repository_worktrees(repository) if w.name == name), None
            )
        except (OSError, WorktreeError):
            observed = None
        raise CreationError(message, observed)
    return Worktree(label=f"{repository.name}/{name}", path=Path(root))


def check_name_unused(name: str, cwd: Path, repository: Repository) -> None:
    """Raise WorktreeError when a workspace of REPOSITORY already has NAME.

    REPOSITORY is the one CWD is in. The workspace may be anywhere: the main
    checkout, a worktree, or a workspace jj still records whose folder is gone,
    for which the error gives the commands that clear it.
    """
    label = f"{repository.name}/{name}"
    for workspace, root in _workspaces(cwd):
        if workspace != name:
            continue
        if root is not None and (root / ".jj" / "repo").is_dir():
            raise WorktreeError(
                f"{name} names this repository's main checkout; choose another name"
            )
        if root is not None and _holds_added_workspace(root):
            raise WorktreeError(
                f"{label} already exists; open it with: worktrees open {label}"
            )
        missing = (
            "jj records no folder for it"
            if root is None
            else f"its folder, {display_path(root)}, no longer holds it"
        )
        raise WorktreeError(
            f"jj still records workspace {name}, but {missing}; "
            + f"to create it again, first run: {_forget_workspace_command(name, repository.checkout)}"
        )


def rename_workspace(worktree: Worktree, name: str) -> Worktree:
    """Rename WORKTREE's jj workspace NAME and return the worktree under its new label.

    jj changes only the name it records: the folder, its working copy, and
    the Git worktree backing it stay as they are. Raises WorktreeError with
    jj's message when jj refuses, such as for a name another workspace has.
    """
    _ = _jj(worktree, "workspace", "rename", name)
    return Worktree(label=f"{worktree.repository_name}/{name}", path=worktree.path)


def _forget_workspace_command(name: str, checkout: Path) -> str:
    """Return the shell command that drops workspace NAME from CHECKOUT's repository.

    The workspace's folder is gone, and CHECKOUT is the repository's main
    checkout. In a colocated repository jj backs each workspace with a Git
    worktree, which forgetting the workspace leaves registered, so Git would
    refuse a new worktree at the same folder; the command prunes it too.
    Pruning drops only Git worktrees whose folders are gone.
    """
    quoted = shlex.quote(str(checkout))
    command = f"jj -R {quoted} workspace forget {shlex.quote(name)}"
    if (checkout / ".git").exists():
        command += f" && git -C {quoted} worktree prune"
    return command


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
        """Whether the worktree holds no task.

        That is, it holds at most an empty, undescribed working copy on
        trunk().
        """
        return all(_is_placeholder(revision) for revision in self.revisions)

    @property
    def unsaved(self) -> tuple[Revision, ...]:
        """The revisions resetting the worktree could orphan.

        They are those not in trunk() and under no bookmark. An empty,
        undescribed working copy holds nothing, so it never counts.
        """
        return tuple(
            revision
            for revision in self.revisions
            if not revision.is_bookmarked and not _is_placeholder(revision)
        )

    @property
    def task(self) -> str:
        """What the worktree is working on.

        It is its newest bookmark, else its newest description's first line,
        else empty.
        """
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
    """Return WORKTREE's state, first snapshotting its working copy.

    The snapshot makes unrecorded edits count. Raises WorktreeError when jj
    fails, such as for a stale working copy, with jj's message.
    """
    result = _jj(
        worktree, "log", "--no-graph", "-r", f"{TRUNK}..@", "-T", _STATUS_TEMPLATE
    )
    revisions: list[Revision] = []
    for record in result.split(_RECORD)[:-1]:
        change_id, working_copy, empty, described, bookmarked, bookmarks, summary = (
            record.split(_FIELD)
        )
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


def revision_id(worktree: Worktree, revset: str) -> str:
    """Resolve exactly one commit for a reset preview or confirmation."""
    commits = _jj(
        worktree, "log", "--no-graph", "-r", revset, "-T", 'commit_id ++ "\\n"'
    ).splitlines()
    if len(commits) != 1:
        raise WorktreeError(f"{revset} must resolve to one revision")
    return commits[0]


def start_on_trunk(worktree: Worktree, destination: str = TRUNK) -> None:
    """Move WORKTREE's working copy to a new empty change on trunk().

    jj abandons the old working copy when it was empty and undescribed; other
    revisions stay in the repository. Raises WorktreeError when jj fails.
    """
    _ = _jj(worktree, "new", destination)


def delete_checkout(worktree: Worktree, *, dry_run: bool) -> None:
    """Delete WORKTREE's checkout with ``jjx workspace remove``.

    That command first snapshots the worktree's working copy. The worktree's
    revisions stay in the repository; ignored files in the checkout are deleted
    with it. jjx refuses anything that is not a workspace ``jj workspace add``
    created. With DRY_RUN, jjx only checks that. jjx's and jj's messages go to
    stderr. Raises WorktreeError when jjx fails.
    """
    command = [
        "jjx",
        "workspace",
        "remove",
        *(["--dry-run"] if dry_run else []),
        "--",
        os.fspath(worktree.path),
    ]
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
        return subprocess.run(
            command,
            cwd=cwd,
            check=False,
            stdout=subprocess.PIPE,
            stderr=stderr,
            text=True,
        )
    except OSError as error:
        raise WorktreeError(f"could not run {command[0]}: {error}") from error
