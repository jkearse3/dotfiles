"""`init`: prepare a run directory with every case for every variant.

`init` copies each variant's skill, builds or fetches each case of the tier, or
only those `--case` names, gives every variant its own copy of every case, lists
those copies, and writes one reviewer brief per variant and case. It starts no
agent.
"""

from __future__ import annotations

import hashlib
import json
import random
import re
import shutil
import stat
import string
import sys
import tempfile
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path

from diff_review_eval.cases import Case, FixtureCase, PrCase, Tier, load_catalog
from diff_review_eval.fixture_repos import (
    FixtureTarget,
    build_fixture,
    write_jj_config,
)
from diff_review_eval.listing import list_repository
from diff_review_eval.pr_repos import (
    add_worktree,
    clone_path,
    fetch_pr,
    prune_worktrees,
)
from diff_review_eval.reviewer_brief import reviewer_brief
from diff_review_eval.run import (
    ReviewBrief,
    RunLayout,
    RunRecord,
    Variant,
    write_record,
)

MAX_VARIANTS = len(string.ascii_uppercase)
_VARIANT_NAME = re.compile(r"[a-z0-9-]+")
_REQUIRED_SKILL_FILES = ("references/reviewer.md", "references/findings.md")


class InitUsageError(Exception):
    """An argument `init` cannot act on; the message names it."""


@dataclass(frozen=True)
class VariantSource:
    """A variant as given on the command line: its name and skill directory."""

    name: str
    skill: Path


def parse_variant(argument: str) -> VariantSource:
    """Parse a `--variant NAME=SKILL-DIR` argument.

    Raises InitUsageError when NAME is not lowercase letters, digits, and
    hyphens, or SKILL-DIR lacks `references/reviewer.md` or
    `references/findings.md`.
    """
    name, separator, directory = argument.partition("=")
    if separator == "" or _VARIANT_NAME.fullmatch(name) is None:
        raise InitUsageError(
            f"--variant {argument}: expected NAME=SKILL-DIR, NAME being lowercase "
            + "letters, digits, and hyphens"
        )
    skill = Path(directory).expanduser().resolve()
    for required in _REQUIRED_SKILL_FILES:
        if not (skill / required).is_file():
            raise InitUsageError(
                f"--variant {argument}: {skill} is not a diff-review skill "
                + f"directory: no {required}"
            )
    return VariantSource(name=name, skill=skill)


def init_run(
    run_dir: Path,
    tier: Tier,
    variants: list[VariantSource],
    cache: Path,
    revision: str,
    case_ids: Sequence[str] = (),
) -> RunLayout:
    """Prepare RUN_DIR for comparing VARIANTS on TIER's cases.

    CASE_IDS, when given, limits the run to those cases of TIER.

    A relative RUN_DIR or CACHE is taken from the current directory, after
    expanding `~`. PR cases are fetched into CACHE first. Everything else is
    built in a temporary directory beside RUN_DIR and renamed into place, and
    only then are the PR worktrees added, so each is registered at its final
    path. On any failure it removes what it made of RUN_DIR, naming on stderr
    any path it cannot remove, and the clones forget its worktrees.

    Raises InitUsageError for an unusable RUN_DIR, variant list, or case ID.
    """
    run_dir = run_dir.expanduser().absolute()
    # Git runs inside the clones, so a relative CACHE would resolve against them.
    cache = cache.expanduser().absolute()
    _check_run_dir(run_dir)
    _check_variants(variants)

    cases = load_catalog().for_tier(tier)
    if len(case_ids) > 0:
        tier_ids = {case.id for case in cases}
        for case_id in case_ids:
            if case_id not in tier_ids:
                raise InitUsageError(f"--case {case_id}: not a case of the {tier} tier")
        cases = [case for case in cases if case.id in case_ids]
    pr_cases = [case for case in cases if isinstance(case, PrCase)]
    for case in pr_cases:
        fetch_pr(case, cache)

    layout = RunLayout(run_dir)
    labels = random.sample(string.ascii_uppercase, len(variants))
    staging = Path(tempfile.mkdtemp(prefix=f".{run_dir.name}.", dir=run_dir.parent))
    try:
        record = _stage(
            RunLayout(staging), layout, tier, cases, variants, labels, revision
        )
        _ = staging.rename(run_dir)
    except BaseException:
        _remove_failed_run(staging)
        raise

    try:
        for case in pr_cases:
            prune_worktrees(case, cache)
            for label in labels:
                add_worktree(case, cache, layout.repository(label, case.id))
        targets = {
            f"{label}/{case}": list_repository(path, layout.jj_config).to_json()
            for label, case, path in layout.repositories()
        }
        _ = layout.targets.write_text(json.dumps(targets, indent=2) + "\n")
    except BaseException:
        _remove_failed_run(run_dir)
        for case in pr_cases:
            if clone_path(cache, case).exists():
                prune_worktrees(case, cache)
        raise

    print(f"{len(record.briefs)} reviewer briefs; run record: {layout.record}")
    return layout


def _remove_failed_run(directory: Path) -> None:
    """Delete DIRECTORY, left by a failed `init`, naming on stderr each path that
    cannot be removed, so the error that caused the cleanup still propagates.
    """

    def report(_function: object, path: str, error: BaseException) -> None:
        if not isinstance(error, FileNotFoundError):
            print(
                f"diff-review-eval: could not remove {path}: {error}", file=sys.stderr
            )

    shutil.rmtree(directory, onexc=report)


def _check_run_dir(run_dir: Path) -> None:
    if run_dir.exists() or run_dir.is_symlink():
        raise InitUsageError(f"{run_dir} already exists")
    if not run_dir.parent.is_dir():
        raise InitUsageError(f"{run_dir.parent} is not a directory")
    for directory in [run_dir.parent, *run_dir.parent.parents]:
        for marker in (".git", ".jj"):
            if (directory / marker).exists():
                raise InitUsageError(
                    f"{run_dir} is inside the working copy at {directory}; "
                    + "choose a run directory outside any Git or jj working copy"
                )


def _check_variants(variants: list[VariantSource]) -> None:
    if not 1 <= len(variants) <= MAX_VARIANTS:
        raise InitUsageError(f"give 1 to {MAX_VARIANTS} variants, not {len(variants)}")
    names = [variant.name for variant in variants]
    for index, name in enumerate(names):
        if name in names[:index]:
            raise InitUsageError(f"variant name {name} is given twice")
    hashes: dict[str, str] = {}
    for variant in variants:
        digest = content_hash(variant.skill)
        if digest in hashes:
            raise InitUsageError(
                f"variants {hashes[digest]} and {variant.name} have identical "
                + "skill directories"
            )
        hashes[digest] = variant.name


def content_hash(directory: Path) -> str:
    """Return the SHA-256 over DIRECTORY's files' relative paths and contents.

    Files are taken in sorted path order, following symbolic links, so a copy
    hashes the same as its source.
    """
    hasher = hashlib.sha256()
    for path in sorted(p for p in directory.rglob("*") if p.is_file()):
        hasher.update(path.relative_to(directory).as_posix().encode() + b"\0")
        hasher.update(path.read_bytes() + b"\0")
    return hasher.hexdigest()


def _stage(
    staging: RunLayout,
    final: RunLayout,
    tier: Tier,
    cases: list[Case],
    sources: list[VariantSource],
    labels: list[str],
    revision: str,
) -> RunRecord:
    variants: list[Variant] = []
    for source, label in zip(sources, labels, strict=True):
        copy = staging.variant(label)
        _copy_variant(source.skill, copy)
        variants.append(
            Variant(
                name=source.name,
                label=label,
                source=str(source.skill),
                content_hash=content_hash(copy),
            )
        )

    write_jj_config(staging.jj_config)
    fixtures = _build_fixtures(staging, cases, labels)

    briefs: list[ReviewBrief] = []
    for label in labels:
        (staging.root / "results" / label).mkdir(parents=True)
        for case in cases:
            brief = staging.brief(label, case.id)
            brief.parent.mkdir(parents=True, exist_ok=True)
            _ = brief.write_text(
                reviewer_brief(
                    case,
                    skill=final.variant(label),
                    repository=final.repository(label, case.id),
                    result=final.result(label, case.id),
                    fixture=fixtures.get(case.id),
                )
            )
            briefs.append(
                ReviewBrief(
                    label=label,
                    case=case.id,
                    brief_path=str(final.brief(label, case.id)),
                    result_path=str(final.result(label, case.id)),
                )
            )

    record = RunRecord(
        tier=tier,
        revision=revision,
        variants=tuple(variants),
        briefs=tuple(briefs),
    )
    write_record(staging.record, record)
    return record


def _copy_variant(source: Path, copy: Path) -> None:
    """Copy the skill directory SOURCE to COPY, following symbolic links, and give
    the owner write permission on everything in the copy.

    A skill installed from the Nix store is read-only, and a read-only copy would
    keep the run directory from being deleted. Modes do not enter the content
    hash.
    """
    _ = shutil.copytree(source, copy, symlinks=False)
    for path in [copy, *copy.rglob("*")]:
        path.chmod(path.stat().st_mode | stat.S_IWUSR)


def _build_fixtures(
    staging: RunLayout, cases: list[Case], labels: list[str]
) -> dict[str, FixtureTarget]:
    builds = staging.root / "fixture-builds"
    fixtures: dict[str, FixtureTarget] = {}
    for case in cases:
        if not isinstance(case, FixtureCase):
            continue
        build = builds / case.id
        fixtures[case.id] = build_fixture(case, build, staging.jj_config)
        for label in labels:
            _ = shutil.copytree(
                build, staging.repository(label, case.id), symlinks=True
            )
    if builds.exists():
        shutil.rmtree(builds)
    for label in labels:
        (staging.root / "repos" / label).mkdir(parents=True, exist_ok=True)
    return fixtures
