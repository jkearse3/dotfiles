"""A run directory: its layout and `run.json`, the record `init` writes.

Every path a later command needs comes from here, so `init`, `judge`, and
`score` agree on the layout:

    run.json          the run record
    jj-config.toml    the configuration jj reads fixtures with
    targets.json      each repository's files, HEAD, and jj @ after init
    changed.json      repositories that differ from targets.json (judge)
    variants/<label>  each variant's skill copy
    repos/<label>     each variant's copy of every case repository
    briefs/<label>    reviewer briefs
    results/<label>   reviewer results
    judging           judge briefs, their case data, and judges.json
    judgments         judge results
"""

from __future__ import annotations

import json
from dataclasses import asdict, dataclass
from pathlib import Path

from diff_review_eval.cases import Tier


class RunError(Exception):
    """A run directory cannot be used; the message says why."""


@dataclass(frozen=True)
class Variant:
    """One version of the diff-review skill in a run.

    `name` is the caller's, shown only in `score`'s output. `label` is a random
    uppercase letter, the only name reviewers and judges see. `source` is the
    directory `init` copied, and `content_hash` the SHA-256 of the copy.
    """

    name: str
    label: str
    source: str
    content_hash: str


@dataclass(frozen=True)
class ReviewBrief:
    """One review a run needs: a variant reviewing a case."""

    label: str
    case: str
    brief_path: str
    result_path: str


@dataclass(frozen=True)
class RunRecord:
    """What `init` prepared: the tier, package revision, variants, and briefs."""

    tier: Tier
    revision: str
    variants: tuple[Variant, ...]
    briefs: tuple[ReviewBrief, ...]

    def variant(self, label: str) -> Variant:
        """Return the variant with LABEL."""
        return next(variant for variant in self.variants if variant.label == label)


@dataclass(frozen=True)
class RunLayout:
    """The paths of a run directory's parts."""

    root: Path

    @property
    def record(self) -> Path:
        return self.root / "run.json"

    @property
    def jj_config(self) -> Path:
        return self.root / "jj-config.toml"

    @property
    def targets(self) -> Path:
        return self.root / "targets.json"

    @property
    def changed(self) -> Path:
        return self.root / "changed.json"

    @property
    def judging(self) -> Path:
        return self.root / "judging"

    @property
    def judges(self) -> Path:
        return self.judging / "judges.json"

    @property
    def judgments(self) -> Path:
        return self.root / "judgments"

    def variant(self, label: str) -> Path:
        return self.root / "variants" / label

    def repository(self, label: str, case: str) -> Path:
        return self.root / "repos" / label / case

    def brief(self, label: str, case: str) -> Path:
        return self.root / "briefs" / label / f"{case}.md"

    def result(self, label: str, case: str) -> Path:
        return self.root / "results" / label / f"{case}.md"

    def repositories(self) -> list[tuple[str, str, Path]]:
        """Return each case repository as (label, case, path), sorted."""
        repos = self.root / "repos"
        return [
            (label_dir.name, case_dir.name, case_dir)
            for label_dir in sorted(repos.iterdir())
            for case_dir in sorted(label_dir.iterdir())
        ]


def write_record(path: Path, record: RunRecord) -> None:
    """Write RECORD to PATH as JSON."""
    document = asdict(record)
    _ = path.write_text(json.dumps(document, indent=2) + "\n")


def read_record(layout: RunLayout) -> RunRecord:
    """Read the run record of LAYOUT's run.

    Raises RunError when the directory holds no run record.
    """
    try:
        document = json.loads(layout.record.read_text())
    except FileNotFoundError:
        raise RunError(f"{layout.root} is not a run directory: no run.json") from None
    tier = document["tier"]
    if tier not in ("quick", "full"):
        raise RunError(f"{layout.record}: unknown tier {tier!r}")
    return RunRecord(
        tier=tier,
        revision=document["revision"],
        variants=tuple(Variant(**variant) for variant in document["variants"]),
        briefs=tuple(ReviewBrief(**brief) for brief in document["briefs"]),
    )
