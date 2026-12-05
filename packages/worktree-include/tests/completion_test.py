"""Completion of worktree-include in real fish and zsh.

The scripts are the ones argparse-completions generated from its parser and
installed beside the worktree-include on PATH.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script


def installed_share() -> Path:
    """Return the share folder beside the worktree-include on PATH."""
    executable = shutil.which("worktree-include")
    if executable is None:
        raise RuntimeError("worktree-include is not on PATH")
    return Path(executable).parent.parent / "share"


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    script = installed_script(installed_share(), shell, "worktree-include")
    return set(complete(shell, script, commandline, cwd=cwd))


def folder_with_a_file_and_a_folder() -> tempfile.TemporaryDirectory[str]:
    """Return a temporary folder holding the file notes.txt and the folder sub."""
    temporary = tempfile.TemporaryDirectory()
    (Path(temporary.name) / "sub").mkdir()
    _ = (Path(temporary.name) / "notes.txt").write_text("")
    return temporary


@final
class CompletionTests(unittest.TestCase):
    def test_completes_options(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertTrue(
                        {"--dry-run", "--help", "--post-checkout"}
                        <= candidates(shell, "worktree-include --", Path(folder))
                    )

    def test_destination_completes_folders_only(self) -> None:
        with folder_with_a_file_and_a_folder() as folder:
            for shell in SHELLS:
                for commandline in ("worktree-include ",):
                    with self.subTest(shell=shell, commandline=commandline):
                        offered = candidates(shell, commandline, Path(folder))
                        self.assertIn("sub/", offered)
                        self.assertNotIn("notes.txt", offered)


if __name__ == "__main__":
    _ = unittest.main()
