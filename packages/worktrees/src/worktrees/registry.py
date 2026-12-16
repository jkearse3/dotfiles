"""The registry: the jj repositories whose worktrees worktrees manages, by name.

The registry is the JSON file ``$XDG_CONFIG_HOME/worktrees/repositories.json``,
``~/.config`` standing in for an unset or relative ``$XDG_CONFIG_HOME``::

    {
      "repositories": {
        "dotfiles": { "path": "~/dotfiles" }
      }
    }

Each key of ``repositories`` is a repository's name, REPO in its worktrees'
labels (see ``worktrees.worktree``), and follows the worktree NAME rule: one
path component that does not start with ``-``. Each entry is an object whose
``path`` is the repository's main checkout, with a leading ``~`` for the home
directory. A missing file, or one without ``repositories``, registers nothing.
Loading fails, naming the file and the problem, for invalid JSON, a key
repeated in any object, a malformed entry, a name breaking the rule, or two
entries naming the same folder once ``~`` is expanded and symlinks resolve.
An entry whose folder no longer exists still loads.

``worktrees repo add``, ``worktrees repo rename``, and ``worktrees repo
remove`` edit it, holding an exclusive lock on a sidecar file beside it,
keeping entry order, unknown top-level keys, and unknown entry fields, and
replacing it at once through any symlink. It can be edited by hand.

Before names, the registry was the plain file
``$XDG_CONFIG_HOME/worktrees/repositories``, one main checkout per line. It is
read only to convert it with ``worktrees repo migrate``; while it is the only
registry, every other command refuses, and once ``repositories.json`` exists it
is never read. It is never modified, so an older worktrees can still read it.
"""

from __future__ import annotations

import fcntl
import json
import os
import tempfile
from collections.abc import Generator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass
from pathlib import Path
from typing import cast

from worktrees.worktree import (
    Repository,
    WorktreeError,
    display_path,
    follows_name_rule,
    is_same_folder,
)


class RegistryError(WorktreeError):
    """The registry cannot be read or written, or breaks its rules."""


class OldRegistryError(WorktreeError):
    """Only the old plain registry exists, so commands other than repo migrate refuse.

    They refuse until it is converted.
    """

    def __init__(self) -> None:
        super().__init__(
            f"the registry {old_registry_path()} is in the old format; "
            + "preview the change with: worktrees repo migrate --dry-run; then run: worktrees repo migrate"
        )


def _config_folder() -> Path:
    config_home = os.environ.get("XDG_CONFIG_HOME", "")
    base = Path(config_home) if os.path.isabs(config_home) else Path.home() / ".config"
    return base / "worktrees"


def registry_path() -> Path:
    """Return the registry file's path, whether or not it exists."""
    return _config_folder() / "repositories.json"


def old_registry_path() -> Path:
    """Return the old plain registry file's path, whether or not it exists."""
    return _config_folder() / "repositories"


def registered_repositories() -> list[Repository]:
    """Return every registered repository, in file order.

    Paths are returned with ``~`` expanded, so one whose folder no longer
    exists is still returned. Raises OldRegistryError when only the old plain
    registry exists, and RegistryError when the registry cannot be read or
    breaks its rules.
    """
    return _load().repositories


class RegistryEdit:
    """The registry's content, loaded under its lock.

    It is for ``editing_registry`` to write back once changed. Each change
    keeps the registry's rules, raising RegistryError rather than breaking one,
    so callers check them first to give their own messages.
    """

    def __init__(
        self, document: dict[str, object], repositories: list[Repository]
    ) -> None:
        # The whole JSON document, unknown keys and fields included, as it is
        # to be written back.
        self.document: dict[str, object] = document
        self._repositories: list[Repository] = repositories
        self.is_changed: bool = False

    @property
    def repositories(self) -> list[Repository]:
        """The registered repositories, in file order, with every change made so far."""
        return list(self._repositories)

    def add(self, name: str, checkout: Path) -> Repository:
        """Register the main checkout CHECKOUT under NAME, and return it.

        The entry comes after every other entry.
        """
        if not follows_name_rule(name):
            raise RegistryError(
                f"repository name {name!r} must be one path component that does not start with -"
            )
        if any(repository.name == name for repository in self._repositories):
            raise RegistryError(f"a repository is already registered as {name}")
        self._check_folder_unregistered(checkout)

        entries = self._entries()
        entries[name] = {"path": display_path(checkout)}
        added = Repository(name=name, checkout=checkout)
        self._repositories.append(added)
        self.is_changed = True
        return added

    def move(self, name: str, checkout: Path) -> Repository:
        """Point registered repository NAME at the main checkout CHECKOUT.

        The entry keeps its position and other fields.
        """
        self._check_folder_unregistered(checkout, except_name=name)
        entry = cast(dict[str, object], self._entries()[name])
        entry["path"] = display_path(checkout)
        moved = Repository(name=name, checkout=checkout)
        self._repositories = [
            moved if repository.name == name else repository
            for repository in self._repositories
        ]
        self.is_changed = True
        return moved

    def rename(self, name: str, new_name: str) -> Repository:
        """Register repository NAME as NEW_NAME instead, and return it.

        The entry keeps its position, path, and other fields.
        """
        if not follows_name_rule(new_name):
            raise RegistryError(
                f"repository name {new_name!r} must be one path component that does not start with -"
            )
        if any(repository.name == new_name for repository in self._repositories):
            raise RegistryError(f"a repository is already registered as {new_name}")
        existing = next(
            (
                repository
                for repository in self._repositories
                if repository.name == name
            ),
            None,
        )
        if existing is None:
            raise RegistryError(f"no repository is registered as {name}")

        # The entries are rebuilt in order, since a dict cannot rename a key in place.
        entries = self._entries()
        renamed_entries = {
            new_name if key == name else key: entry for key, entry in entries.items()
        }
        entries.clear()
        entries.update(renamed_entries)
        renamed = Repository(name=new_name, checkout=existing.checkout)
        self._repositories = [
            renamed if repository.name == name else repository
            for repository in self._repositories
        ]
        self.is_changed = True
        return renamed

    def remove(self, name: str) -> None:
        """Unregister repository NAME."""
        del self._entries()[name]
        self._repositories = [
            repository for repository in self._repositories if repository.name != name
        ]
        self.is_changed = True

    def _entries(self) -> dict[str, object]:
        """The document's ``repositories`` object.

        It is added after the document's other keys when the document had none.
        """
        return cast(dict[str, object], self.document.setdefault("repositories", {}))

    def _check_folder_unregistered(
        self, checkout: Path, *, except_name: str | None = None
    ) -> None:
        for repository in self._repositories:
            if repository.name != except_name and is_same_folder(
                repository.checkout, checkout
            ):
                raise RegistryError(
                    f"{display_path(checkout)} is already registered as {repository.name}"
                )


@contextmanager
def editing_registry() -> Generator[RegistryEdit]:
    """Load the registry under an exclusive lock and yield it for changes.

    It is written back when changed. The lock, a sidecar file beside the
    registry's resolved file, is held until the block ends, so two commands
    editing at once cannot lose each other's change. A block that raises writes
    nothing. The registry is created when missing. Raises OldRegistryError and
    RegistryError as ``registered_repositories`` does, and RegistryError when
    it cannot be written.
    """
    with _registry_lock():
        loaded = _load()
        edit = RegistryEdit(loaded.document, loaded.repositories)
        yield edit
        if edit.is_changed:
            _write_document(edit.document)


def write_converted_registry(repositories: Sequence[Repository]) -> None:
    """Create the registry holding REPOSITORIES, in order.

    REPOSITORIES are those converted from the old plain registry. Raises
    RegistryError, writing nothing, when the registry exists by the time its
    lock is held, or cannot be written.
    """
    with _registry_lock():
        if registry_path().exists():
            raise RegistryError(
                f"{registry_path()} appeared while converting; run worktrees repo migrate again"
            )
        entries: dict[str, object] = {
            repository.name: {"path": display_path(repository.checkout)}
            for repository in repositories
        }
        _write_document({"repositories": entries})


def read_old_registry() -> list[Path]:
    """Return every main checkout in the old plain registry, or [] when it is missing.

    The registry is read as commands once read it. Each line holds one path,
    with a leading ``~`` for the home directory; blank lines and lines starting
    with ``#`` are skipped. Paths are returned with ``~`` expanded, in file
    order, each folder once with its first spelling. Raises RegistryError when
    the file cannot be read.
    """
    try:
        lines = old_registry_path().read_text().splitlines()
    except FileNotFoundError:
        return []
    except OSError as error:
        raise RegistryError(
            f"could not read the registry {old_registry_path()}: {error}"
        ) from error

    checkouts: list[Path] = []
    for line in lines:
        entry = line.strip()
        if entry == "" or entry.startswith("#"):
            continue
        path = Path(entry).expanduser()
        if not any(is_same_folder(path, seen) for seen in checkouts):
            checkouts.append(path)
    return checkouts


@dataclass(frozen=True)
class _Loaded:
    """The registry file's whole JSON document and the repositories it registers."""

    document: dict[str, object]
    repositories: list[Repository]


def _load() -> _Loaded:
    """Read and check the registry.

    A missing one registers nothing unless the old plain registry exists.
    """
    path = registry_path()
    try:
        text = path.read_text()
    except FileNotFoundError:
        if old_registry_path().exists():
            raise OldRegistryError() from None
        return _Loaded(document={}, repositories=[])
    except (OSError, UnicodeError) as error:
        raise RegistryError(f"could not read the registry {path}: {error}") from error

    try:
        return _parse(text)
    except _RuleError as error:
        raise RegistryError(f"the registry {path} is invalid: {error}") from None


class _RuleError(Exception):
    """How the registry's text breaks its rules."""


def _parse(text: str) -> _Loaded:
    try:
        document = cast(
            object, json.loads(text, object_pairs_hook=_object_without_repeated_keys)
        )
    except json.JSONDecodeError as error:
        raise _RuleError(f"it is not valid JSON: {error}") from None
    if not isinstance(document, dict):
        raise _RuleError("it must hold a JSON object")
    document = cast(dict[str, object], document)

    entries = document.get("repositories", {})
    if not isinstance(entries, dict):
        raise _RuleError(
            '"repositories" must be an object mapping each repository\'s name to its entry'
        )
    repositories: list[Repository] = []
    folders: dict[str, str] = {}
    for name, entry in cast(dict[str, object], entries).items():
        if not follows_name_rule(name):
            raise _RuleError(
                f"repository name {name!r} must be one path component that does not start with -"
            )
        path = (
            cast(dict[str, object], entry).get("path")
            if isinstance(entry, dict)
            else None
        )
        if not isinstance(path, str):
            raise _RuleError(
                f'repository {name!r} must be an object with a string "path"'
            )

        try:
            checkout = Path(path).expanduser()
            folder = os.path.realpath(checkout)
        except (RuntimeError, ValueError) as error:
            raise _RuleError(
                f"invalid path for repository {name!r}: {error}"
            ) from error
        if folder in folders:
            raise _RuleError(
                f"repositories {folders[folder]!r} and {name!r} name the same folder, {folder}"
            )
        folders[folder] = name
        repositories.append(Repository(name=name, checkout=checkout))
    return _Loaded(document=document, repositories=repositories)


def _object_without_repeated_keys(pairs: list[tuple[str, object]]) -> dict[str, object]:
    """Build a JSON object from PAIRS, refusing a key that appears twice.

    Otherwise json would let the last of them win.
    """
    document: dict[str, object] = {}
    for key, value in pairs:
        if key in document:
            raise _RuleError(f"key {key!r} appears more than once in one object")
        document[key] = value
    return document


@contextmanager
def _registry_lock() -> Generator[None]:
    """Hold an exclusive lock on the registry's sidecar lock file.

    The lock file sits beside the registry's resolved file.
    """
    # The registry may be a symlink, such as one a home manager placed, so the
    # lock sits beside the file it points to.
    resolved = Path(os.path.realpath(registry_path()))
    lock_path = resolved.with_name(f"{resolved.name}.lock")
    try:
        lock_path.parent.mkdir(parents=True, exist_ok=True)
        descriptor = os.open(lock_path, os.O_RDWR | os.O_CREAT, 0o644)
    except OSError as error:
        raise RegistryError(
            f"could not lock the registry with {lock_path}: {error}"
        ) from error
    try:
        fcntl.flock(descriptor, fcntl.LOCK_EX)
        yield
    finally:
        os.close(descriptor)


def _write_document(document: dict[str, object]) -> None:
    """Replace the registry with DOCUMENT at once.

    A failure never leaves it half written.
    """
    # The registry may be a symlink, such as one a home manager placed, so the
    # file it points to is replaced.
    path = Path(os.path.realpath(registry_path()))
    temporary: Path | None = None
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile(
            "w", dir=path.parent, prefix=".repositories-", delete=False
        ) as file:
            temporary = Path(file.name)
            _ = file.write(json.dumps(document, indent=2, ensure_ascii=False) + "\n")
        os.replace(temporary, path)
    except OSError as error:
        if temporary is not None:
            temporary.unlink(missing_ok=True)
        raise RegistryError(
            f"could not write the registry {registry_path()}: {error}"
        ) from error
