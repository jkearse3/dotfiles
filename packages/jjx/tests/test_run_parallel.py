"""The parallel runner fails the build whenever the suite it runs fails."""

from __future__ import annotations

import shutil
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path
from typing import override

# The package root, which `python -m tests.run_parallel` runs from.
PACKAGE_ROOT = Path(__file__).resolve().parent.parent

PASSING = """\
import unittest

class Passing(unittest.TestCase):
    def test_passes(self):
        print("passing output")
"""

FAILING = """\
import unittest

class Failing(unittest.TestCase):
    def test_fails(self):
        self.assertEqual(1, 2, "the failure message")
"""


class RunParallelTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        self.suite = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.suite)

    def write_module(self, name: str, source: str) -> None:
        _ = (self.suite / name).write_text(textwrap.dedent(source))

    def run_runner(self, *arguments: str) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [
                sys.executable,
                "-m",
                "tests.run_parallel",
                "--start-directory",
                str(self.suite),
                "--top-level-directory",
                str(self.suite),
                *arguments,
            ],
            cwd=PACKAGE_ROOT,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_passes_when_every_test_passes_and_hides_their_output(self) -> None:
        self.write_module("test_passing.py", PASSING)

        result = self.run_runner()

        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("Ran 1 tests", result.stdout)
        self.assertNotIn("passing output", result.stdout)

    def test_fails_and_prints_the_failing_tests_output(self) -> None:
        self.write_module("test_passing.py", PASSING)
        self.write_module("test_failing.py", FAILING)

        result = self.run_runner()

        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn(
            "=== FAIL: test_failing.Failing.test_fails (failed)", result.stdout
        )
        self.assertIn("the failure message", result.stdout)
        self.assertIn("Ran 2 tests", result.stdout)
        self.assertNotIn("passing output", result.stdout)

    def test_fails_a_test_that_runs_past_the_timeout(self) -> None:
        self.write_module(
            "test_hung.py",
            """\
            import time, unittest

            class Hung(unittest.TestCase):
                def test_hangs(self):
                    time.sleep(60)
            """,
        )

        result = self.run_runner("--timeout", "1")

        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("test_hung.Hung.test_hangs (timed out after 1s)", result.stdout)

    def test_fails_when_a_test_module_cannot_be_imported(self) -> None:
        self.write_module("test_passing.py", PASSING)
        self.write_module("test_broken.py", "import a_module_that_does_not_exist\n")

        result = self.run_runner()

        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("a_module_that_does_not_exist", result.stderr)
        self.assertIn("test discovery failed", result.stderr)

    def test_fails_when_no_tests_are_found(self) -> None:
        result = self.run_runner()

        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("no tests found", result.stderr)
