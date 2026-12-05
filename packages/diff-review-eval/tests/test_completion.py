"""Completion of diff-review-eval in real fish and zsh.

The scripts are the ones argparse-completions generated from its parser and
installed beside the program $DIFF_REVIEW_EVAL_CLI names.
"""

from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script
from diff_review_eval.cases import TIERS


def installed_share() -> Path:
    """Return the share folder beside the program $DIFF_REVIEW_EVAL_CLI names."""
    return Path(os.environ["DIFF_REVIEW_EVAL_CLI"]).parent.parent / "share"


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    script = installed_script(installed_share(), shell, "diff-review-eval")
    return set(complete(shell, script, commandline, cwd=cwd))


def folder_with_a_file_and_a_folder() -> tempfile.TemporaryDirectory[str]:
    """Return a temporary folder holding the file notes.txt and the folder sub."""
    temporary = tempfile.TemporaryDirectory()
    (Path(temporary.name) / "sub").mkdir()
    _ = (Path(temporary.name) / "notes.txt").write_text("")
    return temporary


@final
class CompletionTests(unittest.TestCase):
    def test_completes_subcommands(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertEqual(
                        candidates(shell, "diff-review-eval ", Path(folder)),
                        {"score", "init", "judge"},
                    )

    def test_run_dirs_and_cache_completes_folders_only(self) -> None:
        with folder_with_a_file_and_a_folder() as folder:
            for shell in SHELLS:
                for commandline in (
                    "diff-review-eval init ",
                    "diff-review-eval init --cache ",
                    "diff-review-eval judge ",
                    "diff-review-eval score ",
                ):
                    with self.subTest(shell=shell, commandline=commandline):
                        offered = candidates(shell, commandline, Path(folder))
                        self.assertIn("sub/", offered)
                        self.assertNotIn("notes.txt", offered)

    def test_init_tier_completes_its_choices(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertEqual(
                        candidates(
                            shell, "diff-review-eval init --tier ", Path(folder)
                        ),
                        set(TIERS),
                    )


if __name__ == "__main__":
    _ = unittest.main()
