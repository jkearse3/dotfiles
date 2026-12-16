"""Noninteractive lifecycle results and stateless confirmation of a named plan."""

from __future__ import annotations

import hashlib
import json
from collections.abc import Sequence
from dataclasses import dataclass, field

from worktrees.registry import registered_repositories
from worktrees.surfaces import OpenSurface, SurfaceError
from worktrees.worktree import (
    CreationError,
    Worktree,
    WorktreeError,
    repository_worktrees,
)


class RequestError(WorktreeError):
    """A refusal with a stable reason for the caller."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(message)
        self.code = code


def checkout_identity(worktree: Worktree) -> str:
    """Check the label still maps to this folder, then identify its incarnation."""
    repository = next(
        (
            repo
            for repo in registered_repositories()
            if repo.name == worktree.repository_name
        ),
        None,
    )
    if repository is None or worktree not in repository_worktrees(repository):
        raise RequestError(
            "stale_confirmation", f"{worktree.label} changed; retry the command"
        )
    stat = worktree.path.stat()
    return f"{stat.st_dev}/{stat.st_ino}/{getattr(stat, 'st_birthtime_ns', '')}"


def session_ids(surfaces: Sequence[OpenSurface]) -> list[str]:
    """Identify the exact sessions independently of app display order."""
    return sorted(f"{entry.driver.app_id}/{entry.surface.id}" for entry in surfaces)


@dataclass
class Operation:
    """Accumulate observed effects even if a later step fails.

    A JSON request or an explicit token opts out of all interactive defaults.
    A token identifies a plan across processes. It grants no authority and
    never replaces the checks on the worktree itself.
    """

    command: str
    as_json: bool = False
    dry_run: bool = False
    confirm: str | None = None
    details: dict[str, object] = field(default_factory=dict)
    effects: dict[str, object] = field(default_factory=dict)
    blockers: list[str] = field(default_factory=list)

    @property
    def noninteractive(self) -> bool:
        return self.as_json or self.confirm is not None

    def target(self, worktree: Worktree) -> None:
        """Record the resolved name and actual folder, including after a rename."""
        self.details.update(worktree=worktree.label, path=str(worktree.path))

    def check_plan(
        self,
        worktree: Worktree,
        identity: str,
        surfaces: Sequence[OpenSurface] = (),
        **options: object,
    ) -> None:
        """Issue a preview token or require the same targets and options again."""
        self.details.update(options)
        if self.command in ("close", "remove"):
            self.details["sessions_to_close"] = sorted(
                entry.surface.id for entry in surfaces
            )
        plan = [
            self.command,
            worktree.label,
            str(worktree.path),
            identity,
            session_ids(surfaces),
            options,
        ]
        token = hashlib.sha256(json.dumps(plan, sort_keys=True).encode()).hexdigest()[
            :24
        ]
        if self.dry_run:
            self.details["confirmation"] = token
        elif self.confirm != token:
            raise RequestError(
                "stale_confirmation",
                f"{worktree.label} or its plan changed; preview again with --dry-run --json",
            )

    def result(self, error: Exception | None = None) -> dict[str, object]:
        """Return a single result. A failed preview never yields a usable token."""
        record = dict(self.details)
        record.update(
            command=self.command,
            ok=error is None,
            effects=self.effects,
            partial=error is not None
            and (
                len(self.effects) > 0
                or (isinstance(error, CreationError) and error.observed is not None)
            ),
            dry_run=self.dry_run,
            blockers=self.blockers,
        )
        if self.dry_run:
            record["can_proceed"] = error is None
        if error is not None:
            _ = record.pop("confirmation", None)
            if isinstance(error, RequestError):
                code = error.code
            elif len(self.blockers) > 0:
                code = "blocked"
            elif isinstance(error, SurfaceError):
                code = "session_error"
            else:
                code = "operation_failed"
            record.update(error=code, message=str(error))
        return record
