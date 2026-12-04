"""Shared fixtures: variant skill directories, a local stand-in for GitHub, and a
small case catalog that uses it.

Tests that need PR cases run `init` in process against `small_catalog`, whose
PR case lives in a local repository `$DIFF_REVIEW_EVAL_GITHUB_URL` points at.
"""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from dataclasses import dataclass
from io import StringIO
from pathlib import Path
from typing import override
from unittest import mock

from diff_review_eval.cases import Catalog, load_catalog, parse_catalog
from diff_review_eval.commands import init
from diff_review_eval.pr_repos import GITHUB_URL_VARIABLE, git_environment

CLI = os.environ.get("DIFF_REVIEW_EVAL_CLI", "diff-review-eval")


def git(*arguments: str, cwd: Path) -> str:
    """Run git in CWD without user configuration; return its trimmed output."""
    return subprocess.run(
        ["git", *arguments],
        cwd=cwd,
        env=git_environment(),
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()


@dataclass(frozen=True)
class SourceProject:
    """A local project standing in for `owner/project` on GitHub.

    It has three commits, each writing a different `a.txt`: `ancestor`, whose
    `a.txt` is `ancestor_blob`, then `merge_base`, then `head`.
    """

    ancestor: str
    ancestor_blob: str
    merge_base: str
    head: str


def make_source_project(root: Path) -> SourceProject:
    """Create `owner/project.git` under ROOT, serving any commit by ID."""
    work = root / "work"
    work.mkdir(parents=True)
    _ = git("init", "--quiet", "--initial-branch", "main", cwd=work)
    commits: list[str] = []
    for index, (name, text) in enumerate(
        [("a.txt", "zero\n"), ("a.txt", "one\n"), ("a.txt", "two\n")]
    ):
        _ = (work / name).write_text(text)
        _ = git("add", name, cwd=work)
        _ = git(
            "-c",
            "user.name=test",
            "-c",
            "user.email=test@invalid",
            "commit",
            "--quiet",
            "--message",
            f"commit {index}",
            cwd=work,
        )
        commits.append(git("rev-parse", "HEAD", cwd=work))
    ancestor_blob = git("rev-parse", f"{commits[0]}:a.txt", cwd=work)
    bare = root / "owner" / "project.git"
    _ = git("clone", "--quiet", "--bare", str(work), str(bare), cwd=root)
    _ = git("config", "uploadpack.allowAnySHA1InWant", "true", cwd=bare)
    return SourceProject(
        ancestor=commits[0],
        ancestor_blob=ancestor_blob,
        merge_base=commits[1],
        head=commits[2],
    )


def small_catalog(project: SourceProject) -> Catalog:
    """Return a quick-tier catalog shaped like the real one.

    It holds fixtures f01, c2, c2f, and c3, and PR cases `project-1` to
    `project-4`, each the same change of the source project with known bugs G1
    (High) and G2 (Low); project-4's G2 is disputed.
    """
    real = load_catalog()
    fixtures: list[dict[str, object]] = []
    for case in (real.case("f01"), real.case("c2"), real.case("c2f"), real.case("c3")):
        fixture: dict[str, object] = {
            "id": case.id,
            "kind": "fixture",
            "tiers": ["quick"],
            "known_bugs": [
                {"id": bug.id, "severity": bug.severity, "description": bug.description}
                for bug in case.known_bugs
            ],
            "bait": [{"id": b.id, "description": b.description} for b in case.bait],
        }
        if case.id == "c2f":
            fixture["follow_up_of"] = "c2"
        fixtures.append(fixture)
    prs: list[dict[str, object]] = [
        {
            "id": f"project-{number}",
            "kind": "pr",
            "tiers": ["quick"],
            "repository": "owner/project",
            "number": number,
            "merge_base": project.merge_base,
            "head": project.head,
            "title": "Change a",
            "body": "Changes a.",
            "known_bugs": [
                {
                    "id": "G1",
                    "severity": "High",
                    "category": "Logic",
                    "description": "a",
                },
                {
                    "id": "G2",
                    "severity": "Low",
                    "category": "Style",
                    "description": "b",
                    **({"disputed": "b does not hold"} if number == 4 else {}),
                },
            ],
            "bait": [],
        }
        for number in range(1, 5)
    ]
    return parse_catalog(
        {
            "benchmark": {
                "repository": "https://example.invalid/benchmark",
                "commit": "0" * 40,
                "files": "golden/*.json",
                "license": "martian-LICENSE",
            },
            "cases": [*fixtures, *prs],
        }
    )


def make_variant(root: Path, name: str, marker: str) -> Path:
    """Create a minimal diff-review skill directory ROOT/NAME, unique by MARKER."""
    skill = root / name
    (skill / "references").mkdir(parents=True)
    _ = (skill / "SKILL.md").write_text(f"# diff-review {marker}\n")
    _ = (skill / "references" / "reviewer.md").write_text(f"reviewer {marker}\n")
    _ = (skill / "references" / "findings.md").write_text("findings\n")
    return skill


class RunTestCase(unittest.TestCase):
    """A temporary directory holding variants `zulu-one` and `zulu-two`, a source
    project, and a cache, with `$DIFF_REVIEW_EVAL_GITHUB_URL` pointing at it.
    """

    root: Path
    project: SourceProject
    cache: Path
    variants: list[init.VariantSource]

    @override
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        self.project = make_source_project(self.root / "github")
        self.cache = self.root / "cache"
        self.variants = [
            init.VariantSource(
                "zulu-one", make_variant(self.root / "skills", "one", "1")
            ),
            init.VariantSource(
                "zulu-two", make_variant(self.root / "skills", "two", "2")
            ),
        ]
        patcher = mock.patch.dict(
            os.environ, {GITHUB_URL_VARIABLE: (self.root / "github").as_uri()}
        )
        _ = patcher.start()
        self.addCleanup(patcher.stop)

    def init_run(self, name: str = "run") -> Path:
        """Run `init` on the small catalog; return the run directory."""
        run_dir = self.root / "runs" / name
        run_dir.parent.mkdir(exist_ok=True)
        with (
            mock.patch.object(
                init, "load_catalog", return_value=small_catalog(self.project)
            ),
            redirect_stdout(StringIO()),
        ):
            _ = init.init_run(
                run_dir, "quick", self.variants, self.cache, "test-revision"
            )
        return run_dir


def write_results(run_dir: Path, failed: tuple[str, str] | None = None) -> None:
    """Write a stub result for every brief of RUN_DIR's run.

    FAILED, a (label, case) pair, gets a result marking its review failed.
    """
    record = json.loads((run_dir / "run.json").read_text())
    for brief in record["briefs"]:
        text = (
            "FAILED\n"
            if (brief["label"], brief["case"]) == failed
            else f"## Candidates\n\nReview of {brief['case']}.\n"
        )
        _ = Path(brief["result_path"]).write_text(text)


def write_judgments(run_dir: Path, found: dict[str, set[str]]) -> None:
    """Write a judgment for every judge of RUN_DIR's run.

    FOUND maps a label to the known bug IDs its reviews find in every case
    that has them; each found bug gets one major finding matching it, and
    every review gets one wrong extra finding. Other known bugs are missed and
    all bait is absent.
    """
    record = json.loads((run_dir / "run.json").read_text())
    labels = [variant["label"] for variant in record["variants"]]
    for judge in json.loads((run_dir / "judging" / "judges.json").read_text()):
        cases = json.loads(Path(judge["cases_path"]).read_text())["cases"]
        document: dict[str, dict[str, object]] = {}
        for case_id, data in cases.items():
            per_label: dict[str, object] = {}
            for label in labels:
                ids = [bug["id"] for bug in data["known_bugs"]]
                hits = [bug_id for bug_id in ids if bug_id in found.get(label, set())]
                per_label[label] = {
                    "findings": [
                        {
                            "title": f"finds {bug_id}",
                            "category": "behavior",
                            "rating": "major",
                            "misstated": False,
                            "matches": [bug_id],
                        }
                        for bug_id in hits
                    ]
                    + [
                        {
                            "title": "an extra",
                            "category": "text",
                            "rating": "wrong",
                            "misstated": True,
                            "matches": [],
                        }
                    ],
                    "known_bugs": {
                        bug_id: "found" if bug_id in hits else "missed"
                        for bug_id in ids
                    },
                    "bait": {bait["id"]: "absent" for bait in data["bait"]},
                }
            document[case_id] = per_label
        _ = Path(judge["result_path"]).write_text(json.dumps({"cases": document}))
