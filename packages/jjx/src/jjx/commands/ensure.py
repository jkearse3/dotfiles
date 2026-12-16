"""Validate or create a jj workspace for an existing Git checkout.

Git gives every linked worktree a private Git directory below the primary
repository's ``.git/worktrees`` directory. jj can use that private directory
as its Git backend, which gives each linked worktree an independent jj
workspace while all worktrees continue to share the Git object database.
This is an unsupported jj compatibility mechanism, so this module validates
the relationship conservatively instead of treating path names as proof of
identity.

A linked worktree created by ``jj workspace add`` is instead a shared
workspace: its ``.jj/repo`` is a file pointing at another workspace's jj
repository, which is backed by that workspace's Git directory rather than the
new worktree's private one. Such a workspace is accepted unchanged once jj
confirms its root and a backend belonging to this Git repository. It needs no
identity marker, because nothing about it can be repaired here, and no identity
mirroring, because repository-local jj config is shared by every workspace of
the repository and is mirrored in the workspace that owns it.

Only colocated jj workspaces are supported. Before anything else, the jj
workspace containing the path (its nearest ancestor with a ``.jj`` directory)
must have a ``.git`` at its root, unless a separate Git checkout is nested
below that workspace and contains the path. A non-colocated workspace is
rejected with a hint to recreate it with ``jjx workspace add`` or to convert
it with ``jj git colocation enable``, instead of silently resolving to an
enclosing Git checkout.

The normal path through :func:`ensure` preserves an existing compatible
``.jj`` and the working copy. A compatible legacy linked workspace may gain
the identity marker described below, but its jj state is not reinitialized.
New primary checkouts use colocated initialization; new linked worktrees point
jj at their private Git directory. For linked worktrees, an identity marker in
that private directory records the authenticated attachment target. It is
created during initialization or legacy enrollment and advances only after a
successful relocation repair.

The only repair performed here addresses a specific relocation case: moving
the primary repository makes a linked workspace's jj ``git_target`` stale.
After the caller runs ``git worktree repair``, Git can identify the linked
worktree's new private directory. This module rewrites ``git_target`` only if
Git's current registration, the marker, the stale target, and the expected Git
directory layout all agree. It then validates the repaired repository and
attempts to restore the stale target if validation fails, reporting both
errors if restoration also fails. It never repairs Git registration, recreates
an existing jj repository, or modifies working-copy files.

After a checkout is validated or initialized, its commit identity is mirrored
from Git into repository-local jj configuration. Git already resolves the
correct identity for every worktree through ``includeIf gitdir:`` conditions,
which key off the private Git directory below the primary repository; jj scopes
instead key off the workspace checkout path, so a worktree checked out beneath
an unrelated directory would otherwise fall back to jj's default identity. This
module reads Git's resolved ``user.name``, ``user.email``, and SSH signing
selection for the checkout and writes them to the workspace's ``--repo`` jj
config so jj agrees with Git wherever the checkout lives. For a freshly
initialized workspace whose empty working-copy commit still carries jj's default
author, the author is realigned once; a pre-existing workspace's commits are
never rewritten.

``jj git init`` imports remote-tracking bookmarks without tracking them, so the
default branch would otherwise need a manual ``jj bookmark track``. After a
fresh initialization only, this module tracks the default remote bookmark it
derives from the remote ``HEAD`` Git records locally, the same signal jj's own
``trunk()`` detection uses, preferring ``origin`` when several remotes resolve
one. This is a convenience: a missing or ambiguous remote HEAD tracks nothing,
and a detection or tracking failure is reported as a warning rather than failing
the ensure, leaving the validated workspace usable.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
from collections.abc import Sequence
from dataclasses import dataclass
from enum import Enum
from pathlib import Path
from typing import cast

from .process import capture_bytes, checked_bytes


class EnsureError(Exception):
    """A concise, user-facing validation or initialization failure."""


@dataclass(frozen=True)
class GitCheckout:
    """Canonical paths and worktree kind reported by Git for one checkout.

    ``git_dir`` is the checkout-specific Git directory. For a primary
    checkout it is also ``common_git_dir``; for a linked worktree it is the
    private ``.git/worktrees/<name>`` directory while ``common_git_dir`` is
    the primary repository's ``.git`` directory.
    """

    root: Path
    git_dir: Path
    common_git_dir: Path
    primary: bool


@dataclass(frozen=True)
class GitIdentity:
    """The commit identity Git resolves for a checkout, mirrored into jj.

    ``signing_key`` is ``None`` when Git would not SSH-sign this checkout's
    commits; that maps to jj's ``signing.backend = "none"``. A non-null value is
    the signing key selector, mapping to jj's ``ssh`` backend and that key.
    """

    name: str
    email: str
    signing_key: str | None


class Action(Enum):
    """A mutation that execution would perform, or an established no-op."""

    NONE = "compatible jj workspace at {root}"
    INITIALIZE_PRIMARY = "would initialize colocated jj workspace at {root}"
    INITIALIZE_LINKED = "would initialize linked jj workspace at {root} using {git_dir}"
    ENROLL = "would create linked-worktree identity marker {identity}"
    SHARED_WORKSPACE = "no changes: jj workspace at {root} shares the jj repository backed by {backend_git_dir}"
    REPAIR = "would repair eligible stale jj target from {stale} to {git_dir}; post-write validation not run"


@dataclass(frozen=True)
class Inspection:
    """A validated checkout and the mutation required to ensure its jj state.

    ``stale`` is set only for a repair, and ``backend_git_dir`` only for a
    shared workspace, where it is the Git directory backing the shared jj
    repository.
    """

    checkout: GitCheckout
    action: Action
    stale: Path | None = None
    backend_git_dir: Path | None = None


@dataclass(frozen=True)
class Plan:
    """The single action selected by read-only discovery and safety checks."""

    checkout: GitCheckout
    action: Action
    stale: Path | None = None
    backend_git_dir: Path | None = None
    git_identity: GitIdentity | None = None
    track: str | None = None

    def describe(self) -> str:
        """Render the plan for a human; wording is not a machine interface."""
        text = self.action.value.format(
            root=self.checkout.root,
            git_dir=self.checkout.git_dir,
            backend_git_dir=self.backend_git_dir,
            identity=_identity_file(self.checkout),
            stale=self.stale,
        )
        if self.action is Action.NONE and self.git_identity is None:
            return f"no changes: {text}"
        if self.git_identity is not None:
            signing = (
                "enabled" if self.git_identity.signing_key is not None else "disabled"
            )
            text += f"; would mirror jj commit identity {self.git_identity.email} (signing {signing})"
        if self.track is not None:
            text += f"; would track default remote bookmark {self.track}"
        return text


def _run(command: Sequence[str], *, cwd: Path | None = None) -> bytes:
    """Run COMMAND and return stdout with concise launch/failure diagnostics."""
    return checked_bytes(command, error_type=EnsureError, cwd=cwd)


def _line(command: Sequence[str], *, cwd: Path | None = None) -> str:
    """Run a command that must return exactly one non-empty newline-ended line."""
    output = _run(command, cwd=cwd)
    if not output.endswith(b"\n") or b"\n" in output[:-1] or output[:-1] == b"":
        raise EnsureError(f"{' '.join(command)} returned invalid output")
    return os.fsdecode(output[:-1])


def _reject_git_lfs(checkout: GitCheckout) -> None:
    """Reject checkouts whose active attribute files configure the LFS filter."""
    attribute_files: list[Path] = []
    for directory, names, _files in os.walk(checkout.root):
        path = Path(directory)
        if path != checkout.root and (path / ".git").exists():
            names.clear()
            continue
        names[:] = [name for name in names if name not in {".git", ".jj"}]
        attribute_files.append(path / ".gitattributes")
    attribute_files.extend(
        {
            checkout.git_dir / "info" / "attributes",
            checkout.common_git_dir / "info" / "attributes",
        }
    )
    configured = subprocess.run(
        [
            "git",
            "-C",
            os.fspath(checkout.root),
            "config",
            "--path",
            "--get",
            "core.attributesFile",
        ],
        check=False,
        capture_output=True,
    )
    if configured.returncode == 0:
        value = os.fsdecode(configured.stdout).strip()
        if value == "" or "\n" in value:
            raise EnsureError("git config core.attributesFile returned invalid output")
        configured_path = Path(value).expanduser()
        attribute_files.append(
            configured_path
            if configured_path.is_absolute()
            else checkout.root / configured_path
        )
    elif configured.returncode != 1:
        detail = os.fsdecode(configured.stderr).strip()
        suffix = f": {detail}" if detail != "" else ""
        raise EnsureError(f"could not inspect Git attribute configuration{suffix}")
    else:
        config_home = Path(os.environ.get("XDG_CONFIG_HOME", Path.home() / ".config"))
        attribute_files.append(config_home / "git" / "attributes")
    git_prefix = Path(_line(["git", "--exec-path"])).parent.parent
    attribute_files.append(git_prefix / "etc" / "gitattributes")
    for path in attribute_files:
        try:
            lines = path.read_text(errors="surrogateescape").splitlines()
        except FileNotFoundError:
            continue
        except OSError as error:
            raise EnsureError(
                f"could not inspect Git attributes at {path}: {error}"
            ) from error
        for line in lines:
            fields = line.split()
            if (
                len(fields) != 0
                and not fields[0].startswith("#")
                and "filter=lfs" in fields[1:]
            ):
                raise EnsureError(
                    f"Git LFS is not supported by jj; refusing checkout configured by {path}"
                )


def _existing_path(value: str, *, relative_to: Path) -> Path:
    """Resolve command-produced path text to a canonical existing path."""
    path = Path(value)
    try:
        return (path if path.is_absolute() else relative_to / path).resolve(strict=True)
    except (OSError, ValueError) as error:
        raise EnsureError(f"command returned an unusable path: {value}") from error


def _git_path(start: Path, argument: str) -> Path:
    """Return a canonical path from one path-valued ``git rev-parse`` query."""
    return _existing_path(
        _line(["git", "-C", os.fspath(start), "rev-parse", argument]),
        relative_to=start,
    )


def _same_file(first: Path, second: Path, message: str) -> None:
    """Require two paths to identify the same filesystem object."""
    try:
        matches = os.path.samefile(first, second)
    except OSError as error:
        raise EnsureError(f"{message}: {error}") from error
    if not matches:
        raise EnsureError(message)


def _worktree_paths(root: Path) -> list[Path]:
    """Parse the absolute worktree paths from Git's NUL-delimited metadata."""
    output = _run(
        ["git", "-C", os.fspath(root), "worktree", "list", "--porcelain", "-z"]
    )
    paths: list[Path] = []
    for record in output.split(b"\0\0"):
        if record == b"":
            continue
        fields: dict[bytes, bytes] = {}
        for line in record.strip(b"\0").split(b"\0"):
            key, separator, value = line.partition(b" ")
            if separator != b"":
                fields[key] = value
        try:
            path = Path(os.fsdecode(fields[b"worktree"]))
        except (KeyError, UnicodeError) as error:
            raise EnsureError("git returned malformed worktree metadata") from error
        if not path.is_absolute():
            raise EnsureError("git returned a relative worktree path")
        paths.append(path)
    return paths


def discover(start: Path) -> GitCheckout:
    """Discover and authenticate the Git checkout containing ``start``.

    A checkout must appear exactly once in ``git worktree list``. For linked
    worktrees, the private Git directory obtained through the checkout must
    also match the directory obtained through that registration. These checks
    prevent stale or ambiguous Git metadata from becoming input to jj repair.
    """
    root = _git_path(start, "--show-toplevel")
    git_dir = _git_path(root, "--absolute-git-dir")
    common_git_dir = _git_path(root, "--git-common-dir")
    matches: list[Path] = []
    for path in _worktree_paths(root):
        try:
            if os.path.samefile(path, root):
                matches.append(path)
        except OSError:
            continue
    if len(matches) != 1:
        raise EnsureError("Git checkout is not uniquely registered as a worktree")
    primary = os.path.samefile(git_dir, common_git_dir)
    if not primary:
        registered_git = _git_path(matches[0], "--absolute-git-dir")
        _same_file(
            registered_git,
            git_dir,
            "registered worktree does not use the discovered private Git directory",
        )
    return GitCheckout(root, git_dir, common_git_dir, primary)


def _jj_path(root: Path, *arguments: str) -> Path:
    """Run a read-only jj path query without snapshotting the working copy."""
    value = _line(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "--ignore-working-copy",
            "-R",
            os.fspath(root),
            *arguments,
        ]
    )
    return _existing_path(value, relative_to=root)


def _validate(checkout: GitCheckout) -> None:
    """Require jj to use this checkout root and its exact Git directory."""
    _same_file(
        _jj_path(checkout.root, "root"),
        checkout.root,
        "jj root does not match Git checkout",
    )
    _same_file(
        _jj_path(checkout.root, "git", "root"),
        checkout.git_dir,
        "jj repository does not use this checkout's Git directory",
    )


def _is_shared_workspace(root: Path) -> bool:
    """Return whether the jj workspace at ROOT uses another workspace's repository.

    jj stores a workspace's repository as the ``.jj/repo`` directory in the
    workspace that created it, and as a regular file holding a path to that
    directory in every workspace ``jj workspace add`` creates.
    """
    try:
        mode = (root / ".jj" / "repo").lstat().st_mode
    except FileNotFoundError:
        return False
    except OSError as error:
        raise EnsureError(
            f"could not inspect jj repository pointer: {error}"
        ) from error
    return stat.S_ISREG(mode)


def _validate_shared_workspace(checkout: GitCheckout) -> Path:
    """Require jj to use this checkout root and a Git directory of this repository.

    The shared jj repository belongs to the workspace that created it, so its
    Git backend is the Git common directory when that is the primary checkout
    and a linked worktree's private Git directory otherwise. Either is
    accepted when its Git common directory is this checkout's.

    Returns the canonical Git directory backing the shared jj repository.
    """
    _same_file(
        _jj_path(checkout.root, "root"),
        checkout.root,
        "jj root does not match Git checkout",
    )

    backend_git_dir = _jj_path(checkout.root, "git", "root")
    backend_common_git_dir = _existing_path(
        _line(
            [
                "git",
                f"--git-dir={backend_git_dir}",
                "rev-parse",
                "--path-format=absolute",
                "--git-common-dir",
            ]
        ),
        relative_to=backend_git_dir,
    )
    _same_file(
        backend_common_git_dir,
        checkout.common_git_dir,
        "shared jj workspace does not use this repository's Git directory",
    )
    return backend_git_dir


def _git_target(checkout: GitCheckout) -> Path:
    """Return jj's file containing the path to its Git backend."""
    return checkout.root / ".jj" / "repo" / "store" / "git_target"


def _identity_file(checkout: GitCheckout) -> Path:
    """Return the jjx ensure ownership marker in a worktree's private Git dir."""
    return checkout.git_dir / "jj-ensure-target"


def _ensure_identity(checkout: GitCheckout) -> None:
    """Create or validate the linked-worktree attachment identity.

    Creation is exclusive so an existing marker is never overwritten. The
    marker contains the exact private Git directory as raw filesystem bytes.
    If writing or syncing a newly created marker fails, only that marker is
    removed, allowing a later invocation to retry safely.
    """
    path = _identity_file(checkout)
    expected = os.fsencode(checkout.git_dir)
    created = False
    try:
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        created = True
        with os.fdopen(descriptor, "wb") as identity:
            _ = identity.write(expected)
            identity.flush()
            os.fsync(identity.fileno())
    except FileExistsError:
        try:
            mode = path.lstat().st_mode
            actual = path.read_bytes()
        except OSError as error:
            raise EnsureError(
                f"could not inspect jjx ensure attachment identity: {error}"
            ) from error
        if not stat.S_ISREG(mode) or stat.S_ISLNK(mode) or actual != expected:
            raise EnsureError(
                "Git worktree has an incompatible jjx ensure attachment identity"
            )
    except OSError as error:
        cleanup_error: OSError | None = None
        if created:
            try:
                path.unlink()
            except OSError as failure:
                cleanup_error = failure
        suffix = (
            f"; cleanup failed: {cleanup_error}" if cleanup_error is not None else ""
        )
        raise EnsureError(
            f"could not record jjx ensure attachment identity: {error}{suffix}"
        ) from error


def _has_identity(checkout: GitCheckout) -> bool:
    """Return whether a valid identity exists, without creating or changing it."""
    path = _identity_file(checkout)
    try:
        mode = path.lstat().st_mode
        actual = path.read_bytes()
    except FileNotFoundError:
        return False
    except OSError as error:
        raise EnsureError(
            f"could not inspect jjx ensure attachment identity: {error}"
        ) from error
    if (
        not stat.S_ISREG(mode)
        or stat.S_ISLNK(mode)
        or actual != os.fsencode(checkout.git_dir)
    ):
        raise EnsureError(
            "Git worktree has an incompatible jjx ensure attachment identity"
        )
    return True


def _read_identity(checkout: GitCheckout) -> Path:
    """Read a regular, absolute attachment identity for relocation repair."""
    path = _identity_file(checkout)
    try:
        mode = path.lstat().st_mode
        data = path.read_bytes()
    except OSError as error:
        raise EnsureError(
            f"cannot establish relocation identity; reinitialize the linked jj workspace manually: {error}"
        ) from error
    if not stat.S_ISREG(mode) or stat.S_ISLNK(mode):
        raise EnsureError(
            "jjx ensure attachment identity is malformed; leaving .jj unchanged"
        )
    try:
        git_dir = Path(os.fsdecode(data))
    except (UnicodeError, ValueError) as error:
        raise EnsureError(
            "jjx ensure attachment identity is malformed; leaving .jj unchanged"
        ) from error
    if data == b"" or not git_dir.is_absolute():
        raise EnsureError(
            "jjx ensure attachment identity is malformed; leaving .jj unchanged"
        )
    return git_dir


def _read_stale_target(checkout: GitCheckout) -> Path:
    """Read a syntactically valid jj target that no longer exists.

    An existing target means the jj workspace points somewhere real but
    incompatible, which is not evidence of relocation and must not be
    rewritten automatically.
    """
    target_file = _git_target(checkout)
    try:
        mode = target_file.lstat().st_mode
        data = target_file.read_bytes()
    except OSError as error:
        raise EnsureError(
            f"cannot inspect incompatible jj Git target: {error}"
        ) from error
    if not stat.S_ISREG(mode) or stat.S_ISLNK(mode):
        raise EnsureError("incompatible jj Git target is not a regular file")
    try:
        value = os.fsdecode(data).strip()
        stale = Path(value)
    except (UnicodeError, ValueError) as error:
        raise EnsureError("incompatible jj Git target is malformed") from error
    if (
        value == ""
        or data not in {os.fsencode(value), os.fsencode(value) + b"\n"}
        or not stale.is_absolute()
    ):
        raise EnsureError("incompatible jj Git target is malformed")
    if stale.exists():
        raise EnsureError("existing jj repository uses a different Git directory")
    return stale


def _validate_relocation(checkout: GitCheckout, stale: Path) -> None:
    """Prove that ``stale`` and the current Git directory are relocation peers.

    Repair is restricted to linked worktrees. The old target must equal the
    recorded identity, both old and new paths must end in the same
    ``worktrees/<name>`` pair, and the new pair must belong to Git's currently
    discovered common directory. No individual check is sufficient alone;
    together they constrain repair to a primary-repository relocation.
    """
    if checkout.primary:
        raise EnsureError("existing primary jj repository is incompatible")
    if _read_identity(checkout) != stale:
        raise EnsureError(
            "stale jj target does not match this workspace's recorded attachment identity"
        )
    expected_suffix = ("worktrees", checkout.git_dir.name)
    if len(stale.parts) < 2 or stale.parts[-2:] != expected_suffix:
        raise EnsureError("stale jj target does not identify this Git worktree")
    if checkout.git_dir.parts[-2:] != expected_suffix:
        raise EnsureError("current private Git directory has an unexpected layout")
    if (
        stale.parent.parent.name != ".git"
        or checkout.git_dir.parent.parent != checkout.common_git_dir
    ):
        raise EnsureError("stale jj target cannot be tied to the current repository")


def _write_target_atomic(path: Path, value: Path) -> None:
    """Durably stage ``value`` beside ``path`` and atomically replace ``path``.

    Keeping the temporary file in the target directory ensures ``os.replace``
    does not cross filesystems. A failure before replacement leaves the
    original target intact and removes the temporary file.
    """
    descriptor: int | None = None
    temporary: Path | None = None
    try:
        descriptor, name = tempfile.mkstemp(prefix=".git_target.", dir=path.parent)
        temporary = Path(name)
        _ = os.write(descriptor, os.fsencode(value))
        os.fsync(descriptor)
        os.close(descriptor)
        descriptor = None
        os.replace(temporary, path)
        temporary = None
    except OSError as error:
        raise EnsureError(
            f"could not atomically repair jj Git target: {error}"
        ) from error
    finally:
        if descriptor is not None:
            os.close(descriptor)
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def _repair(checkout: GitCheckout) -> None:
    """Repair a proven stale linked-worktree target and validate the result.

    Validation after replacement checks both jj and a fresh Git discovery.
    Once those agree, the identity marker advances to the new private Git
    directory so a later relocation can be authenticated against this one. If
    validation fails, restoration of the stale target is attempted; a failure
    of that rollback is reported alongside the original validation error.
    """
    stale = _read_stale_target(checkout)
    _validate_relocation(checkout, stale)
    target_file = _git_target(checkout)
    original = target_file.read_bytes()
    _write_target_atomic(target_file, checkout.git_dir)
    try:
        _validate(checkout)
        refreshed = discover(checkout.root)
        _same_file(
            refreshed.git_dir,
            checkout.git_dir,
            "Git worktree identity changed during repair",
        )
        _write_target_atomic(_identity_file(checkout), checkout.git_dir)
    except EnsureError as error:
        try:
            _write_target_atomic(target_file, Path(os.fsdecode(original).strip()))
        except EnsureError as rollback_error:
            raise EnsureError(
                f"repair validation failed: {error}; rollback failed: {rollback_error}"
            ) from error
        raise EnsureError(
            f"repair validation failed; restored stale target: {error}"
        ) from error


def _remove_created_jj(path: Path) -> str:
    """Remove initialization-created jj state and return any cleanup detail."""
    try:
        if path.is_symlink() or not path.is_dir():
            path.unlink(missing_ok=True)
        else:
            shutil.rmtree(path)
    except OSError as error:
        return f"; cleanup failed: {error}"
    return ""


def _git_config_value(root: Path, key: str, *, boolean: bool = False) -> str | None:
    """Return one Git config value for ``root``, or ``None`` when it is unset.

    ``git config --get`` exits 1 for a missing key; any other nonzero status is
    a real failure. ``boolean`` normalizes truthy spellings to ``true``/``false``.
    """
    command = ["git", "-C", os.fspath(root), "config"]
    if boolean:
        command.append("--type=bool")
    command.extend(["--get", key])
    result = subprocess.run(command, check=False, capture_output=True)
    if result.returncode == 1:
        return None
    if result.returncode != 0:
        detail = os.fsdecode(result.stderr).strip()
        suffix = f": {detail}" if detail != "" else ""
        raise EnsureError(f"could not read git config {key}{suffix}")
    value = os.fsdecode(result.stdout)
    return value.removesuffix("\n")


def _git_identity(checkout: GitCheckout) -> GitIdentity | None:
    """Resolve Git's commit identity for the checkout, or ``None`` if incomplete.

    Signing is mirrored only for SSH-formatted signing with a selected key,
    matching this environment's configuration; any other shape maps to no jj
    signing rather than guessing an incompatible backend.
    """
    name = _git_config_value(checkout.root, "user.name")
    email = _git_config_value(checkout.root, "user.email")
    if name is None or name == "" or email is None or email == "":
        return None
    signs = (
        _git_config_value(checkout.root, "commit.gpgSign", boolean=True) == "true"
        and _git_config_value(checkout.root, "gpg.format") == "ssh"
    )
    signing_key = _git_config_value(checkout.root, "user.signingKey") if signs else None
    if signing_key == "":
        signing_key = None
    return GitIdentity(
        name=name,
        email=email,
        signing_key=signing_key,
    )


def _jj_config_set(checkout: GitCheckout, key: str, value: str) -> None:
    """Set one repository-local jj config value without snapshotting the tree."""
    _ = _run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "--ignore-working-copy",
            "-R",
            os.fspath(checkout.root),
            "config",
            "set",
            "--repo",
            key,
            value,
        ]
    )


def _identity_changes(
    checkout: GitCheckout, identity: GitIdentity
) -> list[tuple[str, str]]:
    """Compare Git's desired settings with repo pins, even under overrides."""
    output = _run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "--ignore-working-copy",
            "-R",
            os.fspath(checkout.root),
            "config",
            "list",
            "--repo",
            "--include-overridden",
            "-T",
            r'name ++ "\t" ++ json(value) ++ "\n"',
        ]
    )
    current: dict[str, object] = {}
    for line in output.splitlines():
        try:
            key, value = line.split(b"\t", 1)
            current[key.decode()] = cast(object, json.loads(value))
        except ValueError as error:
            raise EnsureError("jj returned invalid repository settings") from error

    settings: list[tuple[str, str]] = [
        ("user.name", identity.name),
        ("user.email", identity.email),
    ]
    if identity.signing_key is not None:
        settings += [
            ("signing.backend", "ssh"),
            ("signing.key", identity.signing_key),
            ("revsets.git-sign-on-push", "~signed() & mine()"),
        ]
    else:
        settings += [
            ("signing.backend", "none"),
            ("revsets.git-sign-on-push", "none()"),
        ]
    return [(key, value) for key, value in settings if current.get(key) != value]


def _align_working_copy_author(checkout: GitCheckout, identity: GitIdentity) -> None:
    """Realign a freshly initialized empty working-copy commit's author to ``identity``.

    jj fixes a commit's author at creation, so the empty working copy created
    during initialization keeps jj's default author until rewritten. Only an
    empty working-copy commit is realigned, so a workspace that already carries
    work is never rewritten; the author is left untouched when it already
    matches, avoiding a needless operation.
    """
    template = 'if(empty, "empty", "nonempty") ++ "\\n" ++ author.email() ++ "\\n" ++ author.name()'
    output = _run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "--ignore-working-copy",
            "-R",
            os.fspath(checkout.root),
            "log",
            "-r",
            "@",
            "--no-graph",
            "-T",
            template,
        ]
    )
    fields = os.fsdecode(output).split("\n")
    if len(fields) < 3:
        raise EnsureError("jj returned malformed working-copy author metadata")
    state, email, name = fields[0], fields[1], fields[2]
    if state != "empty" or (email == identity.email and name == identity.name):
        return
    _ = _run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "-R",
            os.fspath(checkout.root),
            "metaedit",
            "--update-author",
        ]
    )


def _stamp_identity(checkout: GitCheckout, *, fresh_init: bool) -> None:
    """Mirror Git's identity into jj, realigning a freshly created author once."""
    identity = _git_identity(checkout)
    if identity is None:
        return
    for key, value in _identity_changes(checkout, identity):
        _jj_config_set(checkout, key, value)
    if fresh_init:
        _align_working_copy_author(checkout, identity)


def _remote_head_branch(root: Path, remote: str) -> str | None:
    """Return the branch a remote's locally recorded ``HEAD`` points at, or ``None``.

    ``git symbolic-ref`` reads the ``refs/remotes/<remote>/HEAD`` ref that
    ``git clone`` and ``git remote set-head`` record locally, so no network is
    used. It exits 1 when that ref is absent or is not symbolic, which maps to
    ``None``; any other nonzero status, or output not naming a branch under the
    remote, is an unexpected condition and raises.
    """
    ref = f"refs/remotes/{remote}/HEAD"
    result = subprocess.run(
        ["git", "-C", os.fspath(root), "symbolic-ref", "--quiet", ref],
        check=False,
        capture_output=True,
    )
    if result.returncode == 1:
        return None
    if result.returncode != 0:
        detail = os.fsdecode(result.stderr).strip()
        suffix = f": {detail}" if detail != "" else ""
        raise EnsureError(f"could not read remote HEAD for {remote}{suffix}")
    value = os.fsdecode(result.stdout).strip()
    prefix = f"refs/remotes/{remote}/"
    branch = value[len(prefix) :]
    if not value.startswith(prefix) or branch == "":
        raise EnsureError(
            f"git returned an unexpected remote HEAD for {remote}: {value}"
        )
    return branch


def _default_remote_bookmark(checkout: GitCheckout) -> str | None:
    """Return the default branch's remote-tracking bookmark symbol, or ``None``.

    The default is taken from the remote ``HEAD`` Git records locally, exactly
    the signal jj's own ``trunk()`` detection uses. When one remote resolves a
    HEAD it is used; when several do, ``origin`` wins so a conventional clone is
    unambiguous. Anything else, such as no remote HEAD or a multi-remote tie
    without ``origin``, returns ``None`` so nothing is tracked by guess. The
    result is the ``<branch>@<remote>`` symbol accepted by ``jj bookmark track``.
    """
    remotes = os.fsdecode(
        _run(["git", "-C", os.fspath(checkout.root), "remote"])
    ).split()
    heads = {
        remote: branch
        for remote in remotes
        if (branch := _remote_head_branch(checkout.root, remote)) is not None
        and branch != ""
    }
    if len(heads) == 0:
        return None
    remote = (
        "origin"
        if "origin" in heads
        else next(iter(heads))
        if len(heads) == 1
        else None
    )
    if remote is None:
        return None
    return f"{heads[remote]}@{remote}"


def _detect_default_bookmark(checkout: GitCheckout) -> str | None:
    """Detect the default remote bookmark, warning and yielding ``None`` on failure.

    Detection reads only local Git refs, but unexpected Git output raises
    :class:`EnsureError`. Tracking is a convenience that must never fail an
    ensure or a dry run, so a detection failure becomes a warning and no
    predicted or performed tracking. Both :func:`plan` and
    :func:`_track_default_bookmark` route detection through here so the dry-run
    prediction and the executed action share one warn-and-continue policy.
    """
    try:
        return _default_remote_bookmark(checkout)
    except EnsureError as error:
        print(
            f"warning: could not determine default remote bookmark: {error}",
            file=sys.stderr,
        )
        return None


def _track_default_bookmark(checkout: GitCheckout) -> None:
    """Track the default remote bookmark after a fresh init; never fatal.

    ``jj git init`` imports remote-tracking bookmarks without tracking them, so
    the default branch would otherwise need a manual ``jj bookmark track``. This
    runs that command for the detected default so pulls keep the local bookmark
    updated. Tracking is a convenience: detection problems and a failed track
    are reported as a warning and swallowed, leaving the validated workspace
    usable rather than failing the whole ensure over a fixable inconvenience.
    """
    symbol = _detect_default_bookmark(checkout)
    if symbol is None:
        return
    result = subprocess.run(
        [
            "jj",
            "--no-pager",
            "--color=never",
            "--ignore-working-copy",
            "-R",
            os.fspath(checkout.root),
            "bookmark",
            "track",
            symbol,
        ],
        check=False,
        capture_output=True,
    )
    if result.returncode != 0:
        detail = os.fsdecode(result.stderr).strip()
        suffix = f": {detail}" if detail != "" else ""
        print(
            f"warning: could not track default remote bookmark {symbol}{suffix}",
            file=sys.stderr,
        )


def inspect(start: Path | None = None) -> Inspection:
    """Classify the validated checkout state without modifying it.

    Raises EnsureError when the path lies in a jj workspace that is not
    colocated, before Git discovery, so every caller rejects it the same way.
    """
    start = Path(".") if start is None else start
    _require_colocated_workspace(start)
    checkout = discover(start)
    _reject_git_lfs(checkout)
    jj_dir = checkout.root / ".jj"
    try:
        mode = jj_dir.lstat().st_mode
    except FileNotFoundError:
        action = (
            Action.INITIALIZE_PRIMARY if checkout.primary else Action.INITIALIZE_LINKED
        )
        return Inspection(checkout, action)
    except OSError as error:
        raise EnsureError(f"could not inspect pre-existing .jj: {error}") from error

    if not stat.S_ISDIR(mode) or stat.S_ISLNK(mode):
        raise EnsureError("pre-existing .jj is not a compatible directory")
    if _is_shared_workspace(checkout.root):
        backend_git_dir = _validate_shared_workspace(checkout)
        return Inspection(
            checkout, Action.SHARED_WORKSPACE, backend_git_dir=backend_git_dir
        )
    try:
        _validate(checkout)
    except EnsureError:
        stale = _read_stale_target(checkout)
        _validate_relocation(checkout, stale)
        return Inspection(checkout, Action.REPAIR, stale)
    if not checkout.primary and not _has_identity(checkout):
        return Inspection(checkout, Action.ENROLL)
    return Inspection(checkout, Action.NONE)


def _require_colocated_workspace(start: Path) -> None:
    """Reject START when the jj workspace containing it has no ``.git``.

    Only the nearest jj workspace is checked. It passes when it has a ``.git``
    at its root, or when START lies in a separate Git checkout nested below the
    workspace, which is then ensured on its own. Otherwise Git would resolve
    START to an enclosing checkout, or fail, although jj uses the workspace.
    """
    workspace = _jj_workspace_root(start)
    if workspace is None or os.path.lexists(workspace / ".git"):
        return

    result = capture_bytes(
        ["git", "-C", os.fspath(start), "rev-parse", "--show-toplevel"],
        error_type=EnsureError,
    )
    if result.returncode == 0:
        git_root = Path(os.fsdecode(result.stdout.removesuffix(b"\n"))).resolve()
        if workspace in git_root.parents:
            return

    if _is_shared_workspace(workspace):
        hint = (
            "remove it with 'jj workspace remove <name>' (see 'jj workspace list') "
            "and recreate it with 'jjx workspace add'"
        )
    else:
        hint = "convert it with 'jj git colocation enable'"
    raise EnsureError(
        f"jj workspace at {workspace} has no .git; "
        f"jjx supports only colocated jj workspaces; {hint}"
    )


def _jj_workspace_root(start: Path) -> Path | None:
    """Return the nearest canonical ancestor-or-self of START holding a ``.jj``
    directory."""
    try:
        path = start.resolve(strict=True)
    except OSError:
        return None
    for candidate in (path, *path.parents):
        if (candidate / ".jj").is_dir():
            return candidate
    return None


def plan(start: Path | None = None) -> Plan:
    """Select the action :func:`ensure` would take without modifying the checkout.

    All discovery and pre-mutation safety checks are performed. Initialization
    and repair still require their normal post-write validation when executed,
    so a planned action is not a promise that execution will succeed.
    """
    inspection = inspect(start)
    checkout = inspection.checkout
    track = (
        _detect_default_bookmark(checkout)
        if inspection.action in {Action.INITIALIZE_PRIMARY, Action.INITIALIZE_LINKED}
        else None
    )
    git_identity = (
        None
        if inspection.action is Action.SHARED_WORKSPACE
        else _git_identity(checkout)
    )
    if (
        git_identity is not None
        and inspection.action in (Action.NONE, Action.ENROLL)
        and len(_identity_changes(checkout, git_identity)) == 0
    ):
        git_identity = None
    return Plan(
        checkout,
        inspection.action,
        inspection.stale,
        backend_git_dir=inspection.backend_git_dir,
        git_identity=git_identity,
        track=track,
    )


def ensure(start: Path | None = None) -> Path:
    """Ensure ``start`` belongs to a compatible jj-backed Git checkout.

    Existing compatible workspaces are preserved, and a shared workspace
    created by ``jj workspace add`` is returned without any jj writes. An
    incompatible existing workspace is eligible only for the narrowly
    authenticated relocation repair; otherwise the command fails without
    replacing it. If no ``.jj`` exists, initialization uses colocated mode for
    the primary checkout and the private Git directory for a linked worktree.
    Initialization failures remove only the ``.jj`` state created by this
    invocation.
    A path in a jj workspace without ``.git`` is rejected, because only
    colocated workspaces are supported.

    Returns the canonical Git worktree root.
    """
    inspection = inspect(start)
    checkout = inspection.checkout
    jj_dir = checkout.root / ".jj"

    if inspection.action is Action.SHARED_WORKSPACE:
        return checkout.root
    if inspection.action is Action.REPAIR:
        _repair(checkout)
        fresh_init = False
    elif inspection.action is Action.ENROLL:
        _ensure_identity(checkout)
        fresh_init = False
    elif inspection.action is Action.NONE:
        fresh_init = False
    else:
        command = ["jj", "git", "init"]
        if inspection.action is Action.INITIALIZE_PRIMARY:
            command.append("--colocate")
        else:
            command.append(f"--git-repo={checkout.git_dir}")
        command.append(".")
        try:
            _ = _run(command, cwd=checkout.root)
            _validate(checkout)
            refreshed = discover(checkout.root)
            _same_file(
                refreshed.git_dir,
                checkout.git_dir,
                "Git worktree identity changed during initialization",
            )
            if inspection.action is Action.INITIALIZE_LINKED:
                _ensure_identity(checkout)
        except EnsureError as error:
            suffix = _remove_created_jj(jj_dir)
            raise EnsureError(
                f"could not initialize jj repository: {error}{suffix}"
            ) from error
        fresh_init = True

    _stamp_identity(checkout, fresh_init=fresh_init)
    if fresh_init:
        _track_default_bookmark(checkout)
    return checkout.root


def create_parser(prog: str = "jjx ensure") -> argparse.ArgumentParser:
    """Build the command-line parser, including compatibility warnings."""
    parser = argparse.ArgumentParser(
        prog=prog,
        description="Ensure PATH is a valid jj workspace backed by its current Git checkout.",
        epilog=(
            "Linked Git worktrees use jj's unsupported private-Git-directory compatibility "
            "mechanism. Retest jjx ensure after jj upgrades. After moving a primary repository, "
            "run 'git worktree repair' first; jjx ensure can then repair the linked workspace's "
            "stale jj target without replacing its operation history. Workspaces created by "
            "'jj workspace add' share their repository and are accepted unchanged. jj workspaces "
            "without .git are rejected; only colocated workspaces are supported."
        ),
    )
    _ = parser.add_argument("path", metavar="PATH", nargs="?", default=".")
    _ = parser.add_argument(
        "--dry-run",
        action="store_true",
        help="show the validated action without modifying the workspace",
    )
    return parser


def main(
    arguments: Sequence[str] | None = None,
    *,
    prog: str = "jjx ensure",
) -> int:
    """Run the CLI and print the canonical ensured worktree root."""
    namespace = create_parser(prog).parse_args(arguments)
    try:
        path = Path(cast(str, namespace.path))
        if cast(bool, namespace.dry_run):
            print(plan(path).describe())
        else:
            print(ensure(path))
    except EnsureError as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
    return 0
