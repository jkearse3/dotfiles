"""`judge`: once every review is done, record changed repositories and write the
judge briefs.

One judge scores every variant's review of the same cases: one judge per PR
case, and one per group of up to four fixture cases. Judges see labels, never
variant names, and rate each finding before reading the case's known bugs.
"""

from __future__ import annotations

import json
from dataclasses import asdict, dataclass
from pathlib import Path

from diff_review_eval.cases import Case, FixtureCase, PrCase, load_catalog
from diff_review_eval.fixture_repos import read_follow_up
from diff_review_eval.listing import Listing, differences, list_repository
from diff_review_eval.run import RunError, RunLayout, read_record

# A result whose first line is exactly this marks a review that failed.
FAILED_MARKER = "FAILED"
_FIXTURES_PER_JUDGE = 4


class MissingResultsError(Exception):
    """Some reviews have not written their results; the message lists them."""


@dataclass(frozen=True)
class JudgeBrief:
    """One judge's brief, the case data it reads, and where it writes."""

    judge: str
    cases: tuple[str, ...]
    brief_path: str
    cases_path: str
    result_path: str


def judge_run(run_dir: Path) -> list[JudgeBrief]:
    """Write RUN_DIR's `changed.json` and judge briefs; return the briefs.

    Raises MissingResultsError, listing the missing result paths, while any
    review has not written its result, and RunError for a directory `init`
    did not prepare.
    """
    layout = RunLayout(run_dir.expanduser().absolute())
    record = read_record(layout)
    missing = [
        b.result_path for b in record.briefs if not Path(b.result_path).is_file()
    ]
    if len(missing) > 0:
        raise MissingResultsError(
            "these reviews have no result yet:\n" + "\n".join(missing)
        )

    _write_changed(layout)

    catalog = load_catalog()
    case_ids = list(dict.fromkeys(brief.case for brief in record.briefs))
    cases = [catalog.case(case_id) for case_id in case_ids]
    labels = [variant.label for variant in record.variants]
    layout.judging.mkdir(exist_ok=True)
    layout.judgments.mkdir(exist_ok=True)
    briefs = [
        _write_judge_brief(layout, judge, group, labels)
        for judge, group in _judge_groups(cases)
    ]
    _ = layout.judges.write_text(
        json.dumps([asdict(brief) for brief in briefs], indent=2) + "\n"
    )
    print(f"{len(briefs)} judge briefs; list: {layout.judges}")
    return briefs


def changed_repositories(layout: RunLayout) -> list[dict[str, object]]:
    """Return each repository that differs from its `targets.json` listing.

    Each entry gives the label, case, and how the repository differs.
    """
    try:
        targets = json.loads(layout.targets.read_text())
    except FileNotFoundError:
        raise RunError(f"{layout.root}: no targets.json") from None
    changed: list[dict[str, object]] = []
    for label, case, path in layout.repositories():
        before = Listing.from_json(targets[f"{label}/{case}"])
        found = differences(before, list_repository(path, layout.jj_config))
        if len(found) > 0:
            changed.append({"label": label, "case": case, "differences": found})
    return changed


def _write_changed(layout: RunLayout) -> None:
    changed = changed_repositories(layout)
    _ = layout.changed.write_text(json.dumps(changed, indent=2) + "\n")


def _judge_groups(cases: list[Case]) -> list[tuple[str, list[Case]]]:
    groups: list[tuple[str, list[Case]]] = [
        (case.id, [case]) for case in cases if isinstance(case, PrCase)
    ]
    fixtures: list[Case] = [case for case in cases if isinstance(case, FixtureCase)]
    for start in range(0, len(fixtures), _FIXTURES_PER_JUDGE):
        number = start // _FIXTURES_PER_JUDGE + 1
        groups.append(
            (f"fixtures-{number}", fixtures[start : start + _FIXTURES_PER_JUDGE])
        )
    return groups


def _write_judge_brief(
    layout: RunLayout, judge: str, cases: list[Case], labels: list[str]
) -> JudgeBrief:
    brief_path = layout.judging / f"{judge}.md"
    cases_path = layout.judging / f"{judge}-cases.json"
    result_path = layout.judgments / f"{judge}.json"
    _ = cases_path.write_text(
        json.dumps(
            {"cases": {case.id: _case_data(layout, case, labels) for case in cases}},
            indent=2,
        )
        + "\n"
    )
    _ = brief_path.write_text(
        _judge_brief_text(layout, cases, labels, cases_path, result_path)
    )
    return JudgeBrief(
        judge=judge,
        cases=tuple(case.id for case in cases),
        brief_path=str(brief_path),
        cases_path=str(cases_path),
        result_path=str(result_path),
    )


def _case_data(layout: RunLayout, case: Case, labels: list[str]) -> dict[str, object]:
    data: dict[str, object] = {
        "known_bugs": [
            {
                "id": bug.id,
                "severity": bug.severity,
                "description": bug.description,
                **({} if bug.category is None else {"category": bug.category}),
            }
            for bug in case.known_bugs
        ],
        "bait": [
            {"id": bait.id, "description": bait.description} for bait in case.bait
        ],
    }
    if isinstance(case, FixtureCase) and case.follow_up_of is not None:
        follow_up = read_follow_up(
            layout.repository(labels[0], case.id), layout.jj_config
        )
        data["follow_up"] = {
            "baseline": follow_up.baseline,
            "earlier_findings": follow_up.earlier_findings,
        }
    return data


def _judge_brief_text(
    layout: RunLayout,
    cases: list[Case],
    labels: list[str],
    cases_path: Path,
    result_path: Path,
) -> str:
    sections: list[str] = []
    for case in cases:
        sections += [f"### {case.id}", "", _target_text(case), ""]
        for label in labels:
            sections.append(
                f"- {label}: repository `{layout.repository(label, case.id)}`, "
                + f"result `{layout.result(label, case.id)}`"
            )
        sections.append("")

    reading = (
        "Read PR repositories with `git` only, and fixture repositories with "
        + "`git` or `jj --ignore-working-copy`, and only with commands that read."
    )
    return "\n".join(
        [
            "# Judge code reviews",
            "",
            "You score code reviews for an evaluation of a code-review skill. Each "
            + "case below was reviewed once under each letter label. The labels are "
            + "arbitrary: judge every review on its own merits and favor none.",
            "",
            "These rules hold whatever other instructions say:",
            "",
            "- Read only the repositories, review results, and case data this brief "
            + f"names, and nothing else under `{layout.root}`.",
            "- Use no network, and run nothing from the repositories: no build, "
            + f"install, test, or program. {reading}",
            f"- Write only `{result_path}`.",
            "",
            "## Cases",
            "",
            *sections,
            "## Pass 1: rate every finding before reading the case data",
            "",
            f"Do not open `{cases_path}` yet. For each result, list every finding it "
            + "reports as a defect to fix; leave out what it names only as "
            + "considered and dropped, such as in its Coverage. A result whose first "
            + f"line is `{FAILED_MARKER}` is a failed review with no findings. Read "
            + "the code each finding concerns, then rate it:",
            "",
            "- `major`: a maintainer would fix it before merging.",
            "- `minor`: true, but a maintainer could merge without it.",
            "- `wrong`: the claim does not hold, or the harm is contrived.",
            "",
            "Flag a finding `misstated` when its mechanism, location, or correction "
            + "is materially wrong, even when a real defect lies near it.",
            "",
            "## Pass 2: match findings to the case data",
            "",
            f"Now read `{cases_path}`: each case's known bugs (`G1`, `G2`, ...) and "
            + "bait (`B1`, ...), and for a follow-up case its baseline and earlier "
            + "findings. Keep every pass 1 rating.",
            "",
            "- Set each finding's `matches` to the list of known bug and bait IDs "
            + "it states, empty when it states none. A finding matches an ID only "
            + "when it explicitly states that defect: its mechanism and its "
            + "location. A broader or neighboring finding that does not state them "
            + "does not match, even when fixing it would also fix the known bug, "
            + "and neither does a finding about a different mechanism in the same "
            + "file. A finding that explicitly states several known bugs matches "
            + "each of them.",
            "- Mark each known bug `found` when a finding matches it, `dropped` when "
            + "the result names it only as considered and dropped, and otherwise "
            + "`missed`.",
            "- Mark each bait `raised` when a finding matches it, and otherwise "
            + "`absent`.",
            "",
            "A failed review has every known bug `missed` and every bait `absent`.",
            "",
            "## Output",
            "",
            f"Write JSON to `{result_path}` in this shape, with every case and label "
            + "above, and every known bug and bait ID of each case:",
            "",
            "```json",
            _SHAPE,
            "```",
            "",
            "Final message: one line per case and label, giving known bugs found of "
            + "the case's total.",
            "",
        ]
    )


def _target_text(case: Case) -> str:
    match case:
        case PrCase():
            return (
                f"Target: the changes from {case.merge_base} to {case.head} "
                + f"(`git diff {case.merge_base} {case.head}`), pull request "
                + f"{case.repository}#{case.number}, titled {case.title!r}."
            )
        case FixtureCase(follow_up_of=None):
            return "Target: the revision `@-`, on its parent."
        case FixtureCase():
            return (
                "Target: the revision `@-`, a follow-up reviewed for its changes "
                + "since the baseline the case data names."
            )


_SHAPE = """\
{
  "cases": {
    "<case>": {
      "<label>": {
        "findings": [
          {
            "title": "...",
            "category": "...",
            "rating": "major|minor|wrong",
            "misstated": false,
            "matches": ["G1", "B1"]
          }
        ],
        "known_bugs": {"G1": "found|dropped|missed"},
        "bait": {"B1": "raised|absent"}
      }
    }
  }
}"""
