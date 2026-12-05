"""Completion of scratch-sweep in real fish and zsh.

The scripts are the ones argparse-completions generated from its parser and
installed beside the scratch-sweep on PATH.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script
from scratch_sweep.cli import SWEEP_KINDS


def installed_share() -> Path:
    """Return the share folder beside the scratch-sweep on PATH."""
    executable = shutil.which("scratch-sweep")
    if executable is None:
        raise RuntimeError("scratch-sweep is not on PATH")
    return Path(executable).parent.parent / "share"


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    script = installed_script(installed_share(), shell, "scratch-sweep")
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
                        candidates(shell, "scratch-sweep ", Path(folder)),
                        {"clean", "report"},
                    )

    def test_kind_completes_the_sweep_kinds(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertEqual(
                        candidates(shell, "scratch-sweep clean --kind ", Path(folder)),
                        set(SWEEP_KINDS),
                    )


if __name__ == "__main__":
    _ = unittest.main()
