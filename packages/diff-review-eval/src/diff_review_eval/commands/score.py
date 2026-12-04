"""`score`: validate the judges' judgments and print the run's totals as Markdown.

Totals compare only the variants of one run: a later run's models, cases, or
judges differ, so its numbers are context, not a baseline.
"""

from __future__ import annotations

import json
import re
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, cast

from diff_review_eval.cases import SEVERE, Case, load_catalog
from diff_review_eval.commands.judge import FAILED_MARKER
from diff_review_eval.run import RunError, RunLayout, RunRecord, read_record

type Rating = Literal["major", "minor", "wrong"]
type KnownBugStatus = Literal["found", "dropped", "missed"]
type BaitStatus = Literal["raised", "absent"]

_RATINGS: tuple[Rating, ...] = ("major", "minor", "wrong")
_KNOWN_BUG_STATUSES: tuple[KnownBugStatus, ...] = ("found", "dropped", "missed")
_BAIT_STATUSES: tuple[BaitStatus, ...] = ("raised", "absent")


class JudgmentError(Exception):
    """A judgment is missing or malformed; the message names the file and problem."""


@dataclass(frozen=True)
class Finding:
    """One finding a review reported, as its judge rated and matched it.

    `matches` holds the known bug and bait IDs it describes, and is empty for
    an extra.
    """

    title: str
    category: str
    rating: Rating
    misstated: bool
    matches: tuple[str, ...]


@dataclass(frozen=True)
class ReviewJudgment:
    """A judge's verdict on one variant's review of one case."""

    findings: tuple[Finding, ...]
    known_bugs: dict[str, KnownBugStatus]
    bait: dict[str, BaitStatus]


# Judgments by case ID, then by variant label.
type Judgments = dict[str, dict[str, ReviewJudgment]]


def score_run(run_dir: Path) -> str:
    """Return RUN_DIR's scores as Markdown.

    Raises JudgmentError while a judgment is missing or breaks the judgment
    shape, and RunError for a directory `judge` has not prepared.
    """
    layout = RunLayout(run_dir.expanduser().absolute())
    record = read_record(layout)
    try:
        judges = json.loads(layout.judges.read_text())
        changed = json.loads(layout.changed.read_text())
    except FileNotFoundError as error:
        raise RunError(f"{error.filename} is missing; run judge first") from None

    catalog = load_catalog()
    labels = [variant.label for variant in record.variants]
    judgments: Judgments = {}
    for judge in judges:
        cases = [catalog.case(case_id) for case_id in judge["cases"]]
        judgments.update(read_judgment(Path(judge["result_path"]), cases, labels))

    failed = {
        (brief.label, brief.case)
        for brief in record.briefs
        if _first_line(Path(brief.result_path)) == FAILED_MARKER
    }
    case_ids = list(dict.fromkeys(brief.case for brief in record.briefs))
    return _report(
        record,
        [catalog.case(case_id) for case_id in case_ids],
        judgments,
        failed,
        changed,
        whole_tier=len(case_ids) == len(catalog.for_tier(record.tier)),
    )


def read_judgment(path: Path, cases: list[Case], labels: list[str]) -> Judgments:
    """Read the judgment at PATH of CASES, each reviewed under every one of LABELS.

    Raises JudgmentError naming PATH and the problem when the file is missing,
    is not in the judgment shape, omits or adds a case or label, omits or
    repeats a known bug or bait ID, matches a finding to an ID its case lacks,
    or gives a known bug or bait a status its findings contradict: `found` or
    `raised` when no finding matches it, any other status when one does.
    """

    def failure(problem: str) -> JudgmentError:
        return JudgmentError(f"{path}: {problem}")

    try:
        document = json.loads(path.read_text(), object_pairs_hook=_unique_keys)
    except FileNotFoundError:
        raise failure("missing; its judge has not written it") from None
    except (json.JSONDecodeError, _DuplicateKeyError) as error:
        raise failure(str(error)) from None

    by_case = _object(
        _object(document, "the judgment", failure).get("cases"), "cases", failure
    )
    for extra in sorted(by_case.keys() - {case.id for case in cases}):
        raise failure(f"case {extra} is not one of this judge's cases")

    judgments: Judgments = {}
    for case in cases:
        if case.id not in by_case:
            raise failure(f"omits case {case.id}")
        by_label = _object(by_case[case.id], f"case {case.id}", failure)
        for extra in sorted(by_label.keys() - set(labels)):
            raise failure(f"case {case.id}: {extra} is not one of the run's labels")
        judgments[case.id] = {}
        for label in labels:
            if label not in by_label:
                raise failure(f"case {case.id}: omits label {label}")

            judgments[case.id][label] = _review_judgment(
                by_label[label],
                case,
                _prefixed(failure, f"case {case.id}, label {label}"),
            )
    return judgments


type _Failure = Callable[[str], JudgmentError]


def _prefixed(failure: _Failure, where: str) -> _Failure:
    return lambda problem: failure(f"{where}: {problem}")


def _review_judgment(value: object, case: Case, failure: _Failure) -> ReviewJudgment:
    fields = _object(value, "the review", failure)
    known_ids = [bug.id for bug in case.known_bugs]
    bait_ids = [bait.id for bait in case.bait]

    findings = tuple(
        _finding(item, f"findings[{index}]", set(known_ids) | set(bait_ids), failure)
        for index, item in enumerate(_list(fields.get("findings"), "findings", failure))
    )
    matched = {match for finding in findings for match in finding.matches}

    known_bugs = _statuses(
        fields.get("known_bugs"), "known_bugs", known_ids, _KNOWN_BUG_STATUSES, failure
    )
    for bug_id, status in known_bugs.items():
        if status == "found" and bug_id not in matched:
            raise failure(f"known bug {bug_id} is found, but no finding matches it")
        if status != "found" and bug_id in matched:
            raise failure(f"known bug {bug_id} is {status}, but a finding matches it")
    bait = _statuses(fields.get("bait"), "bait", bait_ids, _BAIT_STATUSES, failure)
    for bait_id, status in bait.items():
        if status == "raised" and bait_id not in matched:
            raise failure(f"bait {bait_id} is raised, but no finding matches it")
        if status != "raised" and bait_id in matched:
            raise failure(f"bait {bait_id} is {status}, but a finding matches it")
    return ReviewJudgment(findings=findings, known_bugs=known_bugs, bait=bait)


def _finding(value: object, where: str, ids: set[str], failure: _Failure) -> Finding:
    fields = _object(value, where, failure)
    title = fields.get("title")
    category = fields.get("category")
    rating = fields.get("rating")
    misstated = fields.get("misstated")
    matches = fields.get("matches")
    if not isinstance(title, str) or not isinstance(category, str):
        raise failure(f"{where}: title and category must be strings")
    if not isinstance(misstated, bool):
        raise failure(f"{where}: misstated must be true or false")
    if not isinstance(matches, list):
        raise failure(f"{where}: matches must be a list of IDs")
    for match in cast("list[object]", matches):
        if not isinstance(match, str) or match not in ids:
            raise failure(f"{where}: matches {match!r}, an ID its case lacks")
    return Finding(
        title=title,
        category=category,
        rating=_choice(rating, _RATINGS, f"{where}: rating", failure),
        misstated=misstated,
        matches=tuple(cast("list[str]", matches)),
    )


def _statuses[Status: str](
    value: object,
    where: str,
    ids: list[str],
    allowed: tuple[Status, ...],
    failure: _Failure,
) -> dict[str, Status]:
    fields = _object(value, where, failure)
    for extra in sorted(fields.keys() - set(ids)):
        raise failure(f"{where}: {extra} is not an ID of this case")
    statuses: dict[str, Status] = {}
    for item_id in ids:
        if item_id not in fields:
            raise failure(f"{where}: omits {item_id}")
        statuses[item_id] = _choice(
            fields[item_id], allowed, f"{where}: {item_id}", failure
        )
    return statuses


def _choice[Choice: str](
    value: object, allowed: tuple[Choice, ...], where: str, failure: _Failure
) -> Choice:
    for choice in allowed:
        if value == choice:
            return choice
    raise failure(f"{where}: {value!r} is not one of {', '.join(allowed)}")


class _DuplicateKeyError(ValueError):
    pass


def _unique_keys(pairs: list[tuple[str, object]]) -> dict[str, object]:
    keys = [key for key, _ in pairs]
    for index, key in enumerate(keys):
        if key in keys[:index]:
            raise _DuplicateKeyError(f"repeats the key {key}")
    return dict(pairs)


def _object(value: object, where: str, failure: _Failure) -> dict[str, object]:
    if not isinstance(value, dict):
        raise failure(f"{where}: not an object")
    return cast("dict[str, object]", value)


def _list(value: object, where: str, failure: _Failure) -> list[object]:
    if not isinstance(value, list):
        raise failure(f"{where}: not a list")
    return cast("list[object]", value)


def _first_line(path: Path) -> str:
    with path.open() as stream:
        return stream.readline().rstrip("\n")


@dataclass
class _Totals:
    found: int = 0
    known_bugs: int = 0
    severe_found: int = 0
    severe: int = 0
    dropped: int = 0
    missed: int = 0
    disputed_found: int = 0
    disputed: int = 0
    bait_raised: int = 0
    bait: int = 0
    major: int = 0
    minor: int = 0
    wrong: int = 0
    misstated: int = 0
    extras: int = 0
    failed: int = 0


def _report(
    record: RunRecord,
    cases: list[Case],
    judgments: Judgments,
    failed: set[tuple[str, str]],
    changed: list[dict[str, object]],
    *,
    whole_tier: bool,
) -> str:
    variants = record.variants
    totals = {variant.label: _Totals() for variant in variants}
    for case in cases:
        severity = {bug.id: bug.severity for bug in case.known_bugs}
        disputed = {bug.id for bug in case.known_bugs if bug.disputed is not None}
        for label, total in totals.items():
            judgment = judgments[case.id][label]
            for bug_id, status in judgment.known_bugs.items():
                if bug_id in disputed:
                    total.disputed += 1
                    total.disputed_found += status == "found"
                    continue
                total.known_bugs += 1
                total.severe += severity[bug_id] in SEVERE
                total.found += status == "found"
                total.severe_found += status == "found" and severity[bug_id] in SEVERE
                total.dropped += status == "dropped"
                total.missed += status == "missed"
            total.bait += len(judgment.bait)
            total.bait_raised += sum(s == "raised" for s in judgment.bait.values())
            for finding in judgment.findings:
                total.major += finding.rating == "major"
                total.minor += finding.rating == "minor"
                total.wrong += finding.rating == "wrong"
                total.misstated += finding.misstated
                total.extras += len(finding.matches) == 0
            total.failed += (label, case.id) in failed

    lines = [
        "# diff-review-eval scores",
        "",
        f"- Tier: {record.tier}",
        *(
            [f"- Cases: only {', '.join(_code(case.id) for case in cases)}"]
            if not whole_tier
            else []
        ),
        f"- Package revision: {record.revision}",
        "- Variants:",
        *[
            f"  - `{v.name}` (label {v.label}): {_code(v.source)}, SHA-256 "
            + v.content_hash
            for v in variants
        ],
        "",
        "## Totals",
        "",
        "| Variant | Known bugs found | High or Critical found | Dropped | Missed "
        + "| Disputed found | Bait raised | Major | Minor | Wrong | Misstated "
        + "| Extras | Failed reviews |",
        "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- "
        + "| --- |",
    ]
    for variant in variants:
        t = totals[variant.label]
        lines.append(
            f"| `{variant.name}` | {t.found} of {t.known_bugs} | {t.severe_found} of "
            + f"{t.severe} | {t.dropped} | {t.missed} | {t.disputed_found} of "
            + f"{t.disputed} | {t.bait_raised} of {t.bait} "
            + f"| {t.major} | {t.minor} | {t.wrong} | {t.misstated} | {t.extras} "
            + f"| {t.failed} |"
        )

    names = [f"`{variant.name}`" for variant in variants]
    lines += [
        "",
        "## Known bugs found per case",
        "",
        "| Case | Known bugs | " + " | ".join(names) + " |",
        "| --- | --- | " + " | ".join("---" for _ in names) + " |",
    ]
    for case in cases:
        held = {bug.id for bug in case.known_bugs if bug.disputed is None}
        found = [
            sum(
                status == "found" and bug_id in held
                for bug_id, status in judgments[case.id][v.label].known_bugs.items()
            )
            for v in variants
        ]
        lines.append(
            f"| {case.id} | {len(held)} | "
            + " | ".join(str(count) for count in found)
            + " |"
        )

    name_of = {variant.label: variant.name for variant in variants}
    warnings = [
        f"- `{name_of[str(entry['label'])]}` changed its copy of {entry['case']}, so "
        + "that review is invalid: "
        + "; ".join(
            _code(str(item)) for item in cast("list[object]", entry["differences"])
        )
        for entry in changed
    ]
    warnings += [
        f"- `{name_of[label]}` failed its review of {case_id}."
        for label, case_id in sorted(failed)
    ]
    if len(warnings) > 0:
        lines += ["", "## Warnings", "", *warnings]
    return "\n".join(lines) + "\n"


def _code(text: str) -> str:
    """Return TEXT as a Markdown code span, so a path such as `__pycache__` or one
    holding backticks renders literally.
    """
    longest_run = max((len(run) for run in re.findall("`+", text)), default=0)
    fence = "`" * (longest_run + 1)
    padding = " " if text.startswith("`") or text.endswith("`") else ""
    return f"{fence}{padding}{text}{padding}{fence}"
