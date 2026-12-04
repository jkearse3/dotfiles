"""`init`: what a run directory holds, and what init refuses."""

import json
import os
import subprocess
import tempfile
import unittest
from contextlib import chdir, redirect_stderr, redirect_stdout
from io import StringIO
from pathlib import Path
from typing import override
from unittest import mock

from diff_review_eval.commands import init
from diff_review_eval.pr_repos import GITHUB_URL_VARIABLE, FetchError, default_cache

from tests.support import CLI, RunTestCase, git, make_variant, small_catalog


class InitRunTest(RunTestCase):
    def test_writes_one_brief_per_variant_and_case(self) -> None:
        run_dir = self.init_run()

        record = json.loads((run_dir / "run.json").read_text())
        self.assertEqual(record["tier"], "quick")
        self.assertEqual(record["revision"], "test-revision")
        labels = {variant["name"]: variant["label"] for variant in record["variants"]}
        self.assertEqual(set(labels), {"zulu-one", "zulu-two"})
        self.assertEqual(len(record["briefs"]), 8)
        for brief in record["briefs"]:
            text = Path(brief["brief_path"]).read_text()
            reviewer = (
                run_dir / "variants" / brief["label"] / "references" / "reviewer.md"
            )
            self.assertIn(f"`{reviewer}`", text)
            self.assertIn(brief["result_path"], text)
            self.assertNotIn("zulu", text)
        for variant in record["variants"]:
            source = Path(variant["source"])
            copy = run_dir / "variants" / variant["label"]
            self.assertEqual(
                (copy / "references" / "reviewer.md").read_text(),
                (source / "references" / "reviewer.md").read_text(),
            )
            self.assertEqual(variant["content_hash"], init.content_hash(source))

    def test_limits_the_run_to_named_cases(self) -> None:
        run_dir = self.root / "runs" / "some"
        run_dir.parent.mkdir(exist_ok=True)
        with (
            mock.patch.object(
                init, "load_catalog", return_value=small_catalog(self.project)
            ),
            redirect_stdout(StringIO()),
        ):
            _ = init.init_run(
                run_dir,
                "quick",
                self.variants,
                self.cache,
                "test-revision",
                ["c2", "project-1"],
            )
        record = json.loads((run_dir / "run.json").read_text())
        self.assertEqual(
            {brief["case"] for brief in record["briefs"]}, {"c2", "project-1"}
        )
        self.assertEqual(len(record["briefs"]), 4)

    def test_refuses_a_case_outside_the_tier(self) -> None:
        with (
            mock.patch.object(
                init, "load_catalog", return_value=small_catalog(self.project)
            ),
            self.assertRaisesRegex(
                init.InitUsageError, "--case nope: not a case of the quick tier"
            ),
        ):
            _ = init.init_run(
                self.root / "run",
                "quick",
                self.variants,
                self.cache,
                "test-revision",
                ["nope"],
            )

    def test_fixture_copies_are_working_jj_repositories(self) -> None:
        run_dir = self.init_run()
        for label in os.listdir(run_dir / "repos"):
            repository = run_dir / "repos" / label / "c2f"
            log = subprocess.run(
                [
                    "jj",
                    "--ignore-working-copy",
                    "log",
                    "--no-graph",
                    "-r",
                    "@-",
                    "-T",
                    "description",
                ],
                cwd=repository,
                check=True,
                capture_output=True,
                text=True,
                env={**os.environ, "JJ_CONFIG": str(run_dir / "jj-config.toml")},
            ).stdout
            self.assertTrue(log.startswith("feat(tools): add a log rotation script"))
            baseline = git(
                "rev-parse", "refs/diff-review-eval/baseline", cwd=repository
            )
            brief = (run_dir / "briefs" / label / "c2f.md").read_text()
            self.assertIn(
                f"Scope: the changes since the follow-up baseline, {baseline}", brief
            )
            self.assertIn(f"Owning revision:** {baseline[:12]}", brief)

    def test_pr_worktrees_hold_only_the_two_commits(self) -> None:
        run_dir = self.init_run()
        clone = self.cache / "owner" / "project.git"
        worktrees = git("worktree", "list", "--porcelain", cwd=clone)
        for label in os.listdir(run_dir / "repos"):
            repository = run_dir / "repos" / label / "project-1"
            self.assertIn(f"worktree {repository}\n", worktrees + "\n")
            self.assertEqual(
                git("rev-parse", "HEAD", cwd=repository), self.project.head
            )
            self.assertEqual((repository / "a.txt").read_text(), "two\n")

        # The source is gone, so any object fetch would fail; the clone has none.
        _ = (self.root / "github").rename(self.root / "github-gone")
        missing = subprocess.run(
            ["git", "cat-file", "-e", self.project.ancestor_blob],
            cwd=clone,
            capture_output=True,
            check=False,
        )
        self.assertNotEqual(missing.returncode, 0)
        self.assertEqual(git("remote", cwd=clone), "")

    def test_lists_every_repository(self) -> None:
        run_dir = self.init_run()
        targets = json.loads((run_dir / "targets.json").read_text())
        self.assertEqual(len(targets), 8)
        for key, listing in targets.items():
            self.assertIn(
                "README.md" if not key.endswith("project-1") else "a.txt",
                listing["files"],
            )
            self.assertEqual(
                listing["jj_working_copy"] is None, key.endswith("project-1")
            )

    def test_takes_a_relative_cache_from_the_current_directory(self) -> None:
        self.cache = Path("relative-cache")
        with chdir(self.root):
            run_dir = self.init_run()
        clone = self.root / "relative-cache" / "owner" / "project.git"
        self.assertEqual(
            git("rev-parse", f"{self.project.head}^{{commit}}", cwd=clone),
            self.project.head,
        )
        self.assertTrue((run_dir / "run.json").exists())
        self.assertFalse((self.root / "relative-cache" / "relative-cache").exists())

    def test_a_second_run_reuses_the_cache(self) -> None:
        _ = self.init_run("first")
        _ = (self.root / "github").rename(self.root / "github-gone")
        second = self.init_run("second")
        self.assertTrue((second / "run.json").exists())

    def test_a_failed_fetch_leaves_no_run_directory(self) -> None:
        run_dir = self.root / "runs" / "run"
        run_dir.parent.mkdir()
        with (
            mock.patch.dict(
                os.environ, {GITHUB_URL_VARIABLE: (self.root / "nowhere").as_uri()}
            ),
            mock.patch.object(
                init, "load_catalog", return_value=small_catalog(self.project)
            ),
            self.assertRaises(FetchError),
        ):
            _ = init.init_run(
                run_dir, "quick", self.variants, self.cache, "test-revision"
            )
        self.assertEqual(os.listdir(run_dir.parent), [])

    def test_a_failed_build_leaves_no_run_directory(self) -> None:
        run_dir = self.root / "runs" / "run"
        run_dir.parent.mkdir()
        with (
            mock.patch.object(
                init, "load_catalog", return_value=small_catalog(self.project)
            ),
            mock.patch.object(init, "build_fixture", side_effect=RuntimeError("boom")),
            redirect_stdout(StringIO()),
            self.assertRaisesRegex(RuntimeError, "boom"),
        ):
            _ = init.init_run(
                run_dir, "quick", self.variants, self.cache, "test-revision"
            )
        self.assertEqual(os.listdir(run_dir.parent), [])

    def test_a_failure_removes_a_copy_of_a_read_only_variant(self) -> None:
        """A variant copied from a read-only source, as from the Nix store, is
        removed when init fails before or after its run directory is in place.
        """
        for variant in self.variants:
            for path in [variant.skill, *variant.skill.rglob("*")]:
                path.chmod(0o555 if path.is_dir() else 0o444)
        runs = self.root / "runs"
        runs.mkdir()
        for failing in ("build_fixture", "list_repository"):
            with self.subTest(failing=failing):
                stderr = StringIO()
                with (
                    mock.patch.object(
                        init, "load_catalog", return_value=small_catalog(self.project)
                    ),
                    mock.patch.object(init, failing, side_effect=RuntimeError("boom")),
                    redirect_stdout(StringIO()),
                    redirect_stderr(stderr),
                    self.assertRaisesRegex(RuntimeError, "boom"),
                ):
                    _ = init.init_run(
                        runs / failing, "quick", self.variants, self.cache, "test"
                    )
                self.assertEqual(os.listdir(runs), [])
                self.assertEqual(stderr.getvalue(), "")


class DefaultCacheTest(unittest.TestCase):
    def test_uses_an_absolute_xdg_cache_home(self) -> None:
        with mock.patch.dict(os.environ, {"XDG_CACHE_HOME": "/somewhere"}):
            self.assertEqual(default_cache(), Path("/somewhere/diff-review-eval"))

    def test_ignores_a_relative_xdg_cache_home(self) -> None:
        for value in ("", "relative", "~/cache"):
            with (
                self.subTest(value=value),
                mock.patch.dict(os.environ, {"XDG_CACHE_HOME": value}),
            ):
                self.assertEqual(
                    default_cache(), Path.home() / ".cache" / "diff-review-eval"
                )


class InitUsageTest(unittest.TestCase):
    """Refusals checked before any case is fetched or built, through the CLI."""

    @override
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        self.one = make_variant(self.root, "one", "1")

    def run_init(
        self, run_dir: Path, *variants: str
    ) -> subprocess.CompletedProcess[str]:
        arguments = [CLI, "init", str(run_dir), "--tier", "quick"]
        for variant in variants:
            arguments += ["--variant", variant]
        return subprocess.run(arguments, capture_output=True, text=True, check=False)

    def test_refuses_a_run_directory_inside_a_jj_repository(self) -> None:
        (self.root / "repo" / ".jj").mkdir(parents=True)
        result = self.run_init(self.root / "repo" / "run", f"one={self.one}")
        self.assertEqual(result.returncode, 2)
        self.assertIn("inside the working copy", result.stderr)

    def test_refuses_an_existing_run_directory(self) -> None:
        result = self.run_init(self.root, f"one={self.one}")
        self.assertEqual(result.returncode, 2)
        self.assertIn("already exists", result.stderr)

    def test_refuses_identical_variants(self) -> None:
        twin = make_variant(self.root, "twin", "1")
        result = self.run_init(self.root / "run", f"one={self.one}", f"twin={twin}")
        self.assertEqual(result.returncode, 2)
        self.assertIn("identical", result.stderr)

    def test_refuses_a_directory_that_is_not_a_skill(self) -> None:
        result = self.run_init(self.root / "run", f"one={self.root}")
        self.assertEqual(result.returncode, 2)
        self.assertIn("no references/reviewer.md", result.stderr)

    def test_refuses_a_bad_variant_name(self) -> None:
        result = self.run_init(self.root / "run", f"One={self.one}")
        self.assertEqual(result.returncode, 2)
        self.assertIn("NAME=SKILL-DIR", result.stderr)

    def test_requires_a_variant(self) -> None:
        result = self.run_init(self.root / "run")
        self.assertEqual(result.returncode, 2)
        self.assertIn("--variant", result.stderr)

    def test_help_lists_init(self) -> None:
        result = subprocess.run(
            [CLI, "--help"], capture_output=True, text=True, check=True
        )
        self.assertIn("init", result.stdout)


if __name__ == "__main__":
    _ = unittest.main()
