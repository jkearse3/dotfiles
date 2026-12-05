"""argparse-completions' own fish and zsh completions, run in real shells.

The installed argparse-completions is the one on PATH, and its scripts are the
ones it generated from its own pyproject.toml.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    executable = shutil.which("argparse-completions")
    if executable is None:
        raise RuntimeError("argparse-completions is not on PATH")
    share = Path(executable).parent.parent / "share"
    return set(
        complete(
            shell,
            installed_script(share, shell, "argparse-completions"),
            commandline,
            cwd=cwd,
        )
    )


@final
class CompletionTests(unittest.TestCase):
    def test_completes_options_and_folders(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            cwd = Path(directory)
            (cwd / "project").mkdir()
            _ = (cwd / "notes.txt").write_text("")

            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertTrue(
                        {"--out", "--help"}
                        <= candidates(shell, "argparse-completions --", cwd)
                    )
                    for commandline in (
                        "argparse-completions ",
                        "argparse-completions --out ",
                    ):
                        offered = candidates(shell, commandline, cwd)
                        self.assertIn("project/", offered)
                        self.assertNotIn("notes.txt", offered)


if __name__ == "__main__":
    _ = unittest.main()
