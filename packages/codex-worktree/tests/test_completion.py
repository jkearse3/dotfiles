"""The fish and zsh completions, run in real shells against the installed
codex-worktree.

The installed codex-worktree is the one on PATH, and its scripts are the ones
argparse-completions generated from its parser.
"""

from __future__ import annotations

import shutil
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script

PROJECT_ROOT = Path(__file__).resolve().parent.parent


def described(shell: Shell, commandline: str) -> dict[str, str]:
    """Return what SHELL offers for COMMANDLINE in the project folder."""
    executable = shutil.which("codex-worktree")
    if executable is None:
        raise RuntimeError("codex-worktree is not on PATH")
    share = Path(executable).parent.parent / "share"
    return complete(
        shell,
        installed_script(share, shell, "codex-worktree"),
        commandline,
        cwd=PROJECT_ROOT,
    )


def candidates(shell: Shell, commandline: str) -> set[str]:
    """Return what SHELL offers for COMMANDLINE, without descriptions."""
    return set(described(shell, commandline))


@final
class CompletionTests(unittest.TestCase):
    def test_commands(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertTrue(
                    {"status", "sync", "prune", "prepare", "post-checkout"}
                    <= candidates(shell, "codex-worktree ")
                )
                for command in ("sync", "prune"):
                    self.assertIn(
                        "--apply", candidates(shell, f"codex-worktree {command} --")
                    )
                self.assertIn("src/", candidates(shell, "codex-worktree prepare "))
