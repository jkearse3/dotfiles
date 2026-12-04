"""The evaluation cases: review targets with the bugs they hold and the bait in them.

The catalog is `data/cases.json`. `load_catalog` is its one parser: every other
module receives the typed cases it returns.
"""

from __future__ import annotations

import json
import re
from dataclasses import dataclass
from importlib import resources
from typing import Literal, cast, get_args

from diff_review_eval.fixtures import FIXTURE_SOURCES

type Tier = Literal["quick", "full"]
type Severity = Literal["Low", "Medium", "High", "Critical"]

TIERS: tuple[Tier, ...] = get_args(Tier.__value__)
# The severities the High-or-Critical totals count.
SEVERE: frozenset[Severity] = frozenset({"High", "Critical"})


@dataclass(frozen=True)
class KnownBug:
    """A defect the case is known to hold, which a correct review reports.

    `id` is `G<n>`, unique in its case. `category` is the benchmark's category
    for a PR case and None for a fixture case. `disputed` is None for a bug that
    holds, and otherwise why checking it against the code found that it does
    not hold as described; `score` leaves a disputed bug out of recall.
    """

    id: str
    severity: Severity
    description: str
    category: str | None
    disputed: str | None


@dataclass(frozen=True)
class Bait:
    """Something a correct review of the case leaves out. `id` is `B<n>`."""

    id: str
    description: str


@dataclass(frozen=True)
class FixtureCase:
    """A small synthetic jj repository `init` builds, reviewed per revision.

    With `follow_up_of` set, the case is that fixture after a fix squashed into
    its target, reviewed as a follow-up of the original target commit.
    """

    id: str
    tiers: frozenset[Tier]
    known_bugs: tuple[KnownBug, ...]
    bait: tuple[Bait, ...]
    follow_up_of: str | None


@dataclass(frozen=True)
class PrCase:
    """A public pull request, reviewed as a whole from `merge_base` to `head`.

    `repository` is its GitHub `owner/name`. `title` and `body` are the PR's,
    given to the reviewer as context.
    """

    id: str
    tiers: frozenset[Tier]
    known_bugs: tuple[KnownBug, ...]
    bait: tuple[Bait, ...]
    repository: str
    number: int
    merge_base: str
    head: str
    title: str
    body: str


type Case = FixtureCase | PrCase


@dataclass(frozen=True)
class Benchmark:
    """Where the PR cases' known bugs come from, and the license they ship under.

    `license_file` names a file in this package's `data` directory.
    """

    repository: str
    commit: str
    files: str
    license_file: str


@dataclass(frozen=True)
class Catalog:
    """Every case, in catalog order, and the benchmark the PR cases come from."""

    benchmark: Benchmark
    cases: tuple[Case, ...]

    def for_tier(self, tier: Tier) -> list[Case]:
        """Return the cases of TIER, in catalog order."""
        return [case for case in self.cases if tier in case.tiers]

    def case(self, case_id: str) -> Case:
        """Return the case with CASE_ID; raise KeyError when there is none."""
        for case in self.cases:
            if case.id == case_id:
                return case
        raise KeyError(case_id)


class CaseDataError(Exception):
    """The case catalog breaks its format; the message names the case and field."""


def load_catalog() -> Catalog:
    """Load and validate the package's case catalog."""
    text = resources.files("diff_review_eval").joinpath("data/cases.json").read_text()
    return parse_catalog(json.loads(text))


def parse_catalog(raw: object) -> Catalog:
    """Validate RAW, the decoded JSON of a case catalog, and return its cases.

    Raises CaseDataError for a missing or mistyped field, an unknown kind, tier,
    or severity, a duplicate case, known bug, or bait ID, or a fixture case
    without fixture files.
    """
    document = _record(raw, "catalog")
    benchmark = _record(_field(document, "benchmark", "catalog"), "benchmark")
    cases: list[Case] = []
    seen: set[str] = set()
    for index, item in enumerate(_list(_field(document, "cases", "catalog"), "cases")):
        case = _parse_case(_record(item, f"cases[{index}]"), f"cases[{index}]")
        if case.id in seen:
            raise CaseDataError(f"case {case.id}: duplicate case ID")
        seen.add(case.id)
        cases.append(case)
    for case in cases:
        if (
            isinstance(case, FixtureCase)
            and case.follow_up_of is not None
            and case.follow_up_of not in FIXTURE_SOURCES
        ):
            raise CaseDataError(
                f"case {case.id}: follow_up_of: no fixture {case.follow_up_of}"
            )
    return Catalog(
        benchmark=Benchmark(
            repository=_string(benchmark, "repository", "benchmark"),
            commit=_string(benchmark, "commit", "benchmark"),
            files=_string(benchmark, "files", "benchmark"),
            license_file=_string(benchmark, "license", "benchmark"),
        ),
        cases=tuple(cases),
    )


_KNOWN_BUG_ID = re.compile(r"G[1-9][0-9]*")
_BAIT_ID = re.compile(r"B[1-9][0-9]*")


def _parse_case(record: dict[str, object], where: str) -> Case:
    case_id = _string(record, "id", where)
    where = f"case {case_id}"
    kind = _string(record, "kind", where)

    tiers: set[Tier] = set()
    for tier in _list(_field(record, "tiers", where), f"{where}: tiers"):
        match tier:
            case "quick" | "full":
                tiers.add(tier)
            case _:
                raise CaseDataError(f"{where}: tiers: unknown tier {tier!r}")
    if len(tiers) == 0:
        raise CaseDataError(f"{where}: tiers: no tier")

    known_bugs = _parse_known_bugs(record, where, has_category=kind == "pr")
    bait = tuple(
        Bait(
            id=_unique_id(item, "bait", index, _BAIT_ID, where),
            description=_string(
                _record(item, f"{where}: bait[{index}]"),
                "description",
                f"{where}: bait[{index}]",
            ),
        )
        for index, item in enumerate(_list(_field(record, "bait", where), where))
    )
    _reject_duplicates([b.id for b in bait], where, "bait")

    match kind:
        case "fixture":
            follow_up_of = record.get("follow_up_of")
            if follow_up_of is not None and not isinstance(follow_up_of, str):
                raise CaseDataError(f"{where}: follow_up_of: not a string")
            if follow_up_of is None and case_id not in FIXTURE_SOURCES:
                raise CaseDataError(f"{where}: no fixture files for this case")
            return FixtureCase(
                id=case_id,
                tiers=frozenset(tiers),
                known_bugs=known_bugs,
                bait=bait,
                follow_up_of=follow_up_of,
            )
        case "pr":
            number = _field(record, "number", where)
            if not isinstance(number, int):
                raise CaseDataError(f"{where}: number: not an integer")
            return PrCase(
                id=case_id,
                tiers=frozenset(tiers),
                known_bugs=known_bugs,
                bait=bait,
                repository=_string(record, "repository", where),
                number=number,
                merge_base=_string(record, "merge_base", where),
                head=_string(record, "head", where),
                title=_string(record, "title", where),
                body=_string(record, "body", where),
            )
        case _:
            raise CaseDataError(f"{where}: kind: unknown kind {kind!r}")


def _parse_known_bugs(
    record: dict[str, object], where: str, *, has_category: bool
) -> tuple[KnownBug, ...]:
    bugs: list[KnownBug] = []
    for index, item in enumerate(_list(_field(record, "known_bugs", where), where)):
        item_where = f"{where}: known_bugs[{index}]"
        fields = _record(item, item_where)
        bugs.append(
            KnownBug(
                id=_unique_id(item, "known_bugs", index, _KNOWN_BUG_ID, where),
                severity=_severity(_string(fields, "severity", item_where), item_where),
                description=_string(fields, "description", item_where),
                category=(
                    _string(fields, "category", item_where) if has_category else None
                ),
                disputed=(
                    _nonempty(fields, "disputed", item_where)
                    if "disputed" in fields
                    else None
                ),
            )
        )
    _reject_duplicates([bug.id for bug in bugs], where, "known bug")
    return tuple(bugs)


def _severity(value: str, where: str) -> Severity:
    match value:
        case "Low" | "Medium" | "High" | "Critical":
            return value
        case _:
            raise CaseDataError(f"{where}: unknown severity {value!r}")


def _unique_id(
    item: object, field: str, index: int, pattern: re.Pattern[str], where: str
) -> str:
    item_where = f"{where}: {field}[{index}]"
    value = _string(_record(item, item_where), "id", item_where)
    if pattern.fullmatch(value) is None:
        raise CaseDataError(f"{item_where}: id: {value!r} is not {pattern.pattern}")
    return value


def _reject_duplicates(ids: list[str], where: str, noun: str) -> None:
    for index, value in enumerate(ids):
        if value in ids[:index]:
            raise CaseDataError(f"{where}: duplicate {noun} ID {value}")


def _record(value: object, where: str) -> dict[str, object]:
    if not isinstance(value, dict):
        raise CaseDataError(f"{where}: not an object")
    entries = cast("dict[object, object]", value)
    return {str(key): item for key, item in entries.items()}


def _list(value: object, where: str) -> list[object]:
    if not isinstance(value, list):
        raise CaseDataError(f"{where}: not a list")
    return list(value)


def _field(record: dict[str, object], name: str, where: str) -> object:
    if name not in record:
        raise CaseDataError(f"{where}: missing field {name}")
    return record[name]


def _string(record: dict[str, object], name: str, where: str) -> str:
    value = _field(record, name, where)
    if not isinstance(value, str):
        raise CaseDataError(f"{where}: {name}: not a string")
    return value


def _nonempty(record: dict[str, object], name: str, where: str) -> str:
    value = _string(record, name, where)
    if value.strip() == "":
        raise CaseDataError(f"{where}: {name}: empty")
    return value
