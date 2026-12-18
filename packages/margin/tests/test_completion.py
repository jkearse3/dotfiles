"""Completion of margin in real fish and zsh.

The scripts are the ones argparse-completions generated from its parser and
installed beside the margin on PATH.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script


def installed_share() -> Path:
    """Return the share folder beside the margin on PATH."""
    executable = shutil.which("margin")
    if executable is None:
        raise RuntimeError("margin is not on PATH")
    return Path(executable).parent.parent / "share"


def candidates(shell: Shell, commandline: str, cwd: Path) -> set[str]:
    """Return what SHELL offers for COMMANDLINE in CWD."""
    script = installed_script(installed_share(), shell, "margin")
    return set(complete(shell, script, commandline, cwd=cwd))


@final
class CompletionTests(unittest.TestCase):
    def test_completes_subcommands_then_files(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            _ = (Path(folder) / "spec.md").write_text("")
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertLessEqual(
                        {"open", "serve", "prompt", "close", "list", "status", "stop"},
                        candidates(shell, "margin ", Path(folder)),
                    )
                    self.assertIn(
                        "--force", candidates(shell, "margin stop --", Path(folder))
                    )
                    for command in ("open", "serve", "prompt", "close"):
                        self.assertIn(
                            "spec.md",
                            candidates(shell, f"margin {command} ", Path(folder)),
                        )


if __name__ == "__main__":
    _ = unittest.main()
