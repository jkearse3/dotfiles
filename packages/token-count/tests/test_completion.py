"""Completion of token-count in real fish and zsh.

The scripts are the ones argparse-completions generated from its parser and
installed beside the token-count on PATH.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script


def installed_share() -> Path:
    """Return the share folder beside the token-count on PATH."""
    executable = shutil.which("token-count")
    if executable is None:
        raise RuntimeError("token-count is not on PATH")
    return Path(executable).parent.parent / "share"


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    script = installed_script(installed_share(), shell, "token-count")
    return set(complete(shell, script, commandline, cwd=cwd))


def folder_with_a_file_and_a_folder() -> tempfile.TemporaryDirectory[str]:
    """Return a temporary folder holding the file notes.txt and the folder sub."""
    temporary = tempfile.TemporaryDirectory()
    (Path(temporary.name) / "sub").mkdir()
    _ = (Path(temporary.name) / "notes.txt").write_text("")
    return temporary


@final
class CompletionTests(unittest.TestCase):
    def test_completes_options_after_a_dash_and_files_otherwise(self) -> None:
        with folder_with_a_file_and_a_folder() as folder:
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertIn(
                        "--json", candidates(shell, "token-count -", Path(folder))
                    )
                    self.assertIn(
                        "notes.txt",
                        candidates(shell, "token-count --json ", Path(folder)),
                    )


if __name__ == "__main__":
    _ = unittest.main()
