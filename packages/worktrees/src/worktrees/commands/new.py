"""new: create a worktree under ~/.worktrees, registering its repository when needed."""

from __future__ import annotations

import shlex
import sys
from collections.abc import Sequence
from pathlib import Path

from worktrees.commands.repo import register_repository
from worktrees.labels import check_label_fits
from worktrees.surfaces import SurfaceDriver
from worktrees.worktree import (
    Repository,
    RepositoryNotFoundError,
    Worktree,
    WorktreeError,
    check_worktree_name,
    create_worktree,
    main_checkout,
    registered_repository_at,
)


def new_worktree(
    name: str,
    base: str,
    cwd: Path,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> Worktree:
    """Create worktree NAME of the repository CWD is in, on BASE.

    The worktree is created as create_worktree does. A repository not in
    REGISTERED is registered first under its folder name, by
    register_repository's rules, saying so on stderr, so the new worktree is
    managed. Raises WorktreeError, before registering or creating anything,
    when CWD is outside a jj repository or the worktree's label, under the name
    its repository is registered under, is longer than one of DRIVERS' apps
    accepts; when registering refuses, creating nothing; and when
    create_worktree refuses.
    """
    check_worktree_name(name)
    try:
        checkout = main_checkout(cwd)
    except RepositoryNotFoundError as error:
        raise WorktreeError(
            f"{error}; run worktrees new inside the repository the worktree belongs to"
        ) from None
    repository = registered_repository_at(checkout, registered)

    if repository is None:
        # new takes no --name, so a refusal's repo add command is followed by
        # this new again.
        def suggested_add(repository_name: str) -> str:
            return f"worktrees repo add --name {repository_name}; then run: worktrees new {shlex.quote(name)}"

        repository, report = register_repository(
            checkout, None, drivers, suggested_add=suggested_add, new_worktree_name=name
        )
        print(report, file=sys.stderr)
    else:
        check_label_fits(repository.name, name, drivers)
    return create_worktree(name, base, cwd, repository)
