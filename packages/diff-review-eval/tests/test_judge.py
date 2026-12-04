"""`judge`: missing results, changed repositories, and the judge briefs."""

import json
import unittest
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from unittest import mock

from diff_review_eval.commands import judge
from diff_review_eval.commands.judge import MissingResultsError, judge_run

from tests.support import RunTestCase, small_catalog, write_results


class JudgeTest(RunTestCase):
    def judge(self, run_dir: Path) -> list[judge.JudgeBrief]:
        with (
            mock.patch.object(
                judge, "load_catalog", return_value=small_catalog(self.project)
            ),
            redirect_stdout(StringIO()),
        ):
            return judge_run(run_dir)

    def test_refuses_while_a_result_is_missing(self) -> None:
        run_dir = self.init_run()
        write_results(run_dir)
        record = json.loads((run_dir / "run.json").read_text())
        missing = Path(record["briefs"][0]["result_path"])
        missing.unlink()
        with self.assertRaisesRegex(MissingResultsError, str(missing)):
            _ = self.judge(run_dir)
        self.assertFalse((run_dir / "judging").exists())

    def test_writes_one_brief_per_pr_case_and_fixture_group(self) -> None:
        run_dir = self.init_run()
        write_results(run_dir, failed=("A", "f01"))
        briefs = self.judge(run_dir)

        self.assertEqual(
            [brief.judge for brief in briefs],
            ["project-1", "project-2", "project-3", "project-4", "fixtures-1"],
        )
        self.assertEqual(briefs[-1].cases, ("f01", "c2", "c2f", "c3"))
        listed = json.loads((run_dir / "judging" / "judges.json").read_text())
        self.assertEqual(
            [entry["judge"] for entry in listed], [b.judge for b in briefs]
        )
        for brief in briefs:
            text = Path(brief.brief_path).read_text()
            self.assertNotIn("zulu", text)
            self.assertNotIn("run.json", text)
            self.assertIn(brief.result_path, text)
            self.assertIn(brief.cases_path, text)
            self.assertNotIn("known bug G1:", text)

    def test_case_data_carries_the_follow_up_baseline(self) -> None:
        run_dir = self.init_run()
        write_results(run_dir)
        fixtures = self.judge(run_dir)[-1]
        data = json.loads(Path(fixtures.cases_path).read_text())["cases"]
        follow_up = data["c2f"]["follow_up"]
        self.assertEqual(len(follow_up["baseline"]), 40)
        self.assertIn(
            f"Owning revision:** {follow_up['baseline'][:12]}",
            follow_up["earlier_findings"],
        )
        self.assertEqual([bug["id"] for bug in data["c2"]["known_bugs"]], ["G1", "G2"])
        self.assertEqual([bait["id"] for bait in data["c2"]["bait"]], ["B1", "B2"])

    def test_records_repositories_a_review_changed(self) -> None:
        run_dir = self.init_run()
        write_results(run_dir)
        record = json.loads((run_dir / "run.json").read_text())
        first, second = (variant["label"] for variant in record["variants"])
        _ = (run_dir / "repos" / first / "f01" / "notes.txt").write_text("scratch\n")
        _ = (run_dir / "repos" / second / "project-2" / "untracked.py").write_text(
            "x\n"
        )
        _ = self.judge(run_dir)

        changed = json.loads((run_dir / "changed.json").read_text())
        self.assertEqual(
            [
                (entry["label"], entry["case"], entry["differences"])
                for entry in changed
            ],
            sorted(
                [
                    (first, "f01", ["added notes.txt"]),
                    (second, "project-2", ["added untracked.py"]),
                ]
            ),
        )


if __name__ == "__main__":
    _ = unittest.main()
