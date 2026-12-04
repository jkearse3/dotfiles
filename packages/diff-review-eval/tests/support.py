"""Shared fixtures: variant skill directories, a local stand-in for GitHub, and a
small case catalog that uses it.

Tests that need PR cases run `init` in process against `small_catalog`, whose
PR case lives in a local repository `$DIFF_REVIEW_EVAL_GITHUB_URL` points at.
"""

from __future__ import annotations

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
    """Return a catalog of fixtures f01, c2, and c2f plus one PR case `project-1`."""
    real = load_catalog()
    fixtures: list[dict[str, object]] = []
    for case in (real.case("f01"), real.case("c2"), real.case("c2f")):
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
    pr: dict[str, object] = {
        "id": "project-1",
        "kind": "pr",
        "tiers": ["quick"],
        "repository": "owner/project",
        "number": 1,
        "merge_base": project.merge_base,
        "head": project.head,
        "title": "Change a",
        "body": "Changes a.",
        "known_bugs": [
            {"id": "G1", "severity": "High", "category": "Logic", "description": "a"},
            {"id": "G2", "severity": "Low", "category": "Style", "description": "b"},
        ],
        "bait": [],
    }
    return parse_catalog(
        {
            "benchmark": {
                "repository": "https://example.invalid/benchmark",
                "commit": "0" * 40,
                "files": "golden/*.json",
                "license": "martian-LICENSE",
            },
            "cases": [*fixtures, pr],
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
