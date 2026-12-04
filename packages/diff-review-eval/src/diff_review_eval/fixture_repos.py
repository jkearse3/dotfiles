"""Building a fixture case's jj repository.

Fixtures are built with a jj configuration of their own, so the user's
identity, signing, and other settings never reach them.
"""

from __future__ import annotations

import os
import subprocess
from dataclasses import dataclass
from pathlib import Path

from diff_review_eval.cases import FixtureCase
from diff_review_eval.fixtures import FIXTURE_SOURCES
from diff_review_eval.fixtures.follow_up import EARLIER_FINDINGS, FIX

_JJ_CONFIG = """\
[user]
name = "diff-review-eval"
email = "fixture@diff-review-eval.invalid"

[signing]
behavior = "drop"

[ui]
paginate = "never"
"""

_BASE_DESCRIPTION = "chore: initial import\n\nImport the existing code.\n"


@dataclass(frozen=True)
class FollowUp:
    """What a follow-up fixture's review starts from.

    `baseline` is the target commit an earlier review covered, before the fix
    rewrote it; `earlier_findings` is that review's findings, naming it.
    """

    baseline: str
    earlier_findings: str


@dataclass(frozen=True)
class FixtureTarget:
    """The revisions a built fixture holds.

    `base` is the target's parent commit; `commit` and `change` identify the
    target revision, the parent of the repository's empty `@`.
    """

    base: str
    commit: str
    change: str
    follow_up: FollowUp | None


def isolated_jj_environment(config: Path) -> dict[str, str]:
    """Return the environment for jj commands on fixtures, using only CONFIG.

    The caller's JJ_ and GIT_ variables are dropped, and Git reads no global or
    system configuration.
    """
    environment = {
        key: value
        for key, value in os.environ.items()
        if not key.startswith(("JJ_", "GIT_"))
    }
    environment["JJ_CONFIG"] = str(config)
    environment["GIT_CONFIG_GLOBAL"] = os.devnull
    environment["GIT_CONFIG_NOSYSTEM"] = "1"
    return environment


def write_jj_config(path: Path) -> None:
    """Write the fixtures' own jj configuration to PATH."""
    _ = path.write_text(_JJ_CONFIG)


def build_fixture(case: FixtureCase, destination: Path, config: Path) -> FixtureTarget:
    """Build CASE as a colocated jj repository at DESTINATION, which must not exist.

    The base revision holds the source's base files and the target revision its
    target files, described by its description; `@` is an empty child of the
    target. A follow-up case then squashes `FIX` into the target, which keeps
    its change ID, and keeps the original commit reachable through the Git ref
    `refs/diff-review-eval/baseline`.
    """
    source = FIXTURE_SOURCES[
        case.id if case.follow_up_of is None else case.follow_up_of
    ]
    environment = isolated_jj_environment(config)

    def jj(*arguments: str) -> str:
        return _run(["jj", *arguments], destination, environment)

    destination.mkdir(parents=True)
    _ = jj("git", "init", "--colocate")
    _write_files(destination, source.base)
    _ = jj("commit", "--message", _BASE_DESCRIPTION)
    _write_files(destination, source.target)
    _ = jj("commit", "--message", _formatted(source.description))

    base = jj("log", "--no-graph", "-r", "@--", "-T", "commit_id")
    change = jj("log", "--no-graph", "-r", "@-", "-T", "change_id")
    original = jj("log", "--no-graph", "-r", "@-", "-T", "commit_id")
    if case.follow_up_of is None:
        return FixtureTarget(base=base, commit=original, change=change, follow_up=None)

    _write_files(destination, FIX)
    _ = jj("squash")
    _ = _run(
        ["git", "update-ref", "refs/diff-review-eval/baseline", original],
        destination,
        environment,
    )
    return FixtureTarget(
        base=base,
        commit=jj("log", "--no-graph", "-r", "@-", "-T", "commit_id"),
        change=change,
        follow_up=_follow_up(original, change),
    )


def read_follow_up(repository: Path, config: Path) -> FollowUp:
    """Return the follow-up data of a follow-up fixture built at REPOSITORY.

    The baseline is the commit `refs/diff-review-eval/baseline` names, as
    `build_fixture` left it.
    """
    environment = isolated_jj_environment(config)
    baseline = _run(
        ["git", "rev-parse", "refs/diff-review-eval/baseline"], repository, environment
    )
    change = _run(
        ["jj", "--ignore-working-copy", "log", "--no-graph", "-r", baseline]
        + ["-T", "change_id"],
        repository,
        environment,
    )
    return _follow_up(baseline, change)


def _follow_up(baseline: str, change: str) -> FollowUp:
    return FollowUp(
        baseline=baseline,
        earlier_findings=EARLIER_FINDINGS.replace("{commit}", baseline[:12]).replace(
            "{change}", change[:8]
        ),
    )


def _write_files(root: Path, files: dict[str, str]) -> None:
    for relative, text in files.items():
        path = root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        _ = path.write_text(text)


def _formatted(description: str) -> str:
    return subprocess.run(
        ["commit-message", "format"],
        input=description,
        check=True,
        capture_output=True,
        text=True,
    ).stdout


def _run(command: list[str], cwd: Path, environment: dict[str, str]) -> str:
    completed = subprocess.run(
        command, cwd=cwd, env=environment, capture_output=True, text=True, check=False
    )
    if completed.returncode != 0:
        raise FixtureBuildError(
            f"{' '.join(command)} failed in {cwd}: {completed.stderr.strip()}"
        )
    return completed.stdout.strip()


class FixtureBuildError(Exception):
    """A command building a fixture failed; the message names it and its error."""
