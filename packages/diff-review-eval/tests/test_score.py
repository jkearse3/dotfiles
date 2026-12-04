"""`score`: judgment validation and the totals it prints."""

import json
import subprocess
import unittest
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from typing import override
from unittest import mock

from diff_review_eval.commands import judge, score
from diff_review_eval.commands.score import JudgmentError, score_run

from tests.support import (
    CLI,
    RunTestCase,
    small_catalog,
    write_judgments,
    write_results,
)


class ScoreTest(RunTestCase):
    run_dir: Path
    labels: dict[str, str]

    @override
    def setUp(self) -> None:
        super().setUp()
        self.run_dir = self.init_run()
        record = json.loads((self.run_dir / "run.json").read_text())
        self.labels = {v["name"]: v["label"] for v in record["variants"]}
        write_results(self.run_dir, failed=(self.labels["zulu-two"], "c3"))
        catalog = small_catalog(self.project)
        with (
            mock.patch.object(judge, "load_catalog", return_value=catalog),
            redirect_stdout(StringIO()),
        ):
            _ = judge.judge_run(self.run_dir)
        catalog_patch = mock.patch.object(score, "load_catalog", return_value=catalog)
        _ = catalog_patch.start()
        self.addCleanup(catalog_patch.stop)

    def test_prints_totals_and_per_case_counts(self) -> None:
        write_judgments(
            self.run_dir,
            {self.labels["zulu-one"]: {"G1", "G2"}, self.labels["zulu-two"]: {"G1"}},
        )
        report = score_run(self.run_dir)

        # Known bugs: f01 1, c2 2, c2f 2, c3 0, and 2 in each of 4 PR cases, less
        # project-4's disputed G2: 12, of which High or Critical: f01 1, c2 1,
        # c2f 2, and 1 per PR case: 8. zulu-two finds every G1: 7, all of them
        # High, and misses c2f's G2 and the undisputed PR G2s.
        self.assertIn(
            "| `zulu-one` | 12 of 12 | 8 of 8 | 0 | 0 | 1 of 1 | 0 of 4 | 13 | 0 | 8 "
            + "| 8 | 8 | 0 |",
            report,
        )
        self.assertIn(
            "| `zulu-two` | 7 of 12 | 7 of 8 | 0 | 5 | 0 of 1 | 0 of 4 | 7 | 0 | 8 "
            + "| 8 | 8 | 1 |",
            report,
        )
        self.assertIn("| c2 | 2 | 2 | 1 |", report)
        self.assertIn("| project-3 | 2 | 2 | 1 |", report)
        self.assertIn("| project-4 | 1 | 1 | 1 |", report)
        self.assertIn("- Tier: quick", report)
        self.assertIn("- Package revision: test-revision", report)
        self.assertIn("`zulu-two` failed its review of c3.", report)

    def test_warns_about_a_changed_repository(self) -> None:
        write_judgments(self.run_dir, {})
        changed = [
            {
                "label": self.labels["zulu-one"],
                "case": "f01",
                "differences": ["added books/__pycache__/a.pyc", "added `x`"],
            }
        ]
        _ = (self.run_dir / "changed.json").write_text(json.dumps(changed))
        self.assertIn(
            "- `zulu-one` changed its copy of f01, so that review is invalid: "
            + "`added books/__pycache__/a.pyc`; `` added `x` ``",
            score_run(self.run_dir),
        )

    def test_refuses_a_judgment_missing_a_known_bug(self) -> None:
        write_judgments(self.run_dir, {})
        path = self.run_dir / "judgments" / "project-1.json"
        document = json.loads(path.read_text())
        del document["cases"]["project-1"][self.labels["zulu-one"]]["known_bugs"]["G2"]
        _ = path.write_text(json.dumps(document))
        with self.assertRaisesRegex(JudgmentError, f"{path}: .*known_bugs: omits G2"):
            _ = score_run(self.run_dir)

    def test_refuses_found_without_a_matching_finding(self) -> None:
        write_judgments(self.run_dir, {})
        path = self.run_dir / "judgments" / "project-1.json"
        document = json.loads(path.read_text())
        document["cases"]["project-1"][self.labels["zulu-one"]]["known_bugs"]["G1"] = (
            "found"
        )
        _ = path.write_text(json.dumps(document))
        with self.assertRaisesRegex(
            JudgmentError, "known bug G1 is found, but no finding matches it"
        ):
            _ = score_run(self.run_dir)

    def test_refuses_a_matched_known_bug_or_bait_marked_otherwise(self) -> None:
        cases = {
            "known bug G1 is missed": ("c2", "known_bugs", "G1", "missed"),
            "known bug G1 is dropped": ("c2", "known_bugs", "G1", "dropped"),
            "bait B1 is absent": ("c2", "bait", "B1", "absent"),
        }
        for message, (case_id, field, item_id, status) in cases.items():
            with self.subTest(message=message):
                write_judgments(self.run_dir, {})
                path = self.run_dir / "judgments" / "fixtures-1.json"
                document = json.loads(path.read_text())
                review = document["cases"][case_id][self.labels["zulu-one"]]
                review["findings"][0]["matches"] = [item_id]
                review[field][item_id] = status
                _ = path.write_text(json.dumps(document))
                with self.assertRaisesRegex(
                    JudgmentError, f"{message}, but a finding matches it"
                ):
                    _ = score_run(self.run_dir)

    def test_refuses_a_match_to_an_unknown_id(self) -> None:
        write_judgments(self.run_dir, {})
        path = self.run_dir / "judgments" / "project-1.json"
        document = json.loads(path.read_text())
        document["cases"]["project-1"][self.labels["zulu-one"]]["findings"][0][
            "matches"
        ] = ["B1"]
        _ = path.write_text(json.dumps(document))
        with self.assertRaisesRegex(
            JudgmentError, "matches 'B1', an ID its case lacks"
        ):
            _ = score_run(self.run_dir)

    def test_one_finding_matches_several_known_bugs(self) -> None:
        write_judgments(self.run_dir, {})
        path = self.run_dir / "judgments" / "project-1.json"
        document = json.loads(path.read_text())
        review = document["cases"]["project-1"][self.labels["zulu-one"]]
        review["findings"][0]["matches"] = ["G1", "G2"]
        review["known_bugs"] = {"G1": "found", "G2": "found"}
        _ = path.write_text(json.dumps(document))
        self.assertIn("| project-1 | 2 | 2 | 0 |", score_run(self.run_dir))

    def test_refuses_a_missing_judgment(self) -> None:
        write_judgments(self.run_dir, {})
        (self.run_dir / "judgments" / "fixtures-1.json").unlink()
        with self.assertRaisesRegex(JudgmentError, "fixtures-1.json: missing"):
            _ = score_run(self.run_dir)

    def test_refuses_a_repeated_key(self) -> None:
        write_judgments(self.run_dir, {})
        path = self.run_dir / "judgments" / "project-1.json"
        text = path.read_text().replace(
            '"G2": "missed"', '"G2": "missed", "G2": "found"', 1
        )
        _ = path.write_text(text)
        with self.assertRaisesRegex(JudgmentError, "repeats the key G2"):
            _ = score_run(self.run_dir)


class CommandLineTest(unittest.TestCase):
    def test_judge_and_score_exit_1_outside_a_run(self) -> None:
        for command in ("judge", "score"):
            result = subprocess.run(
                [CLI, command, "/nonexistent-run"],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 1)
            self.assertIn("no run.json", result.stderr)


if __name__ == "__main__":
    _ = unittest.main()
