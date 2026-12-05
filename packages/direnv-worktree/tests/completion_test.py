#!/usr/bin/env python3
"""The fish and zsh completions, run in real shells against the installed direnv-worktree.

The installed direnv-worktree is the one on PATH, and its scripts are the ones
argparse-completions generated from its parser.
"""

from __future__ import annotations

import shutil
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script

PROJECT_ROOT = Path(__file__).resolve().parent.parent


def described(shell: Shell, commandline: str) -> dict[str, str]:
    """Return what SHELL offers for COMMANDLINE in the project folder."""
    executable = shutil.which("direnv-worktree")
    if executable is None:
        raise RuntimeError("direnv-worktree is not on PATH")
    share = Path(executable).parent.parent / "share"
    return complete(
        shell,
        installed_script(share, shell, "direnv-worktree"),
        commandline,
        cwd=PROJECT_ROOT,
    )


def candidates(shell: Shell, commandline: str) -> set[str]:
    """Return what SHELL offers for COMMANDLINE, without descriptions."""
    return set(described(shell, commandline))


@final
class CompletionTests(unittest.TestCase):
    def test_completes_subcommands_described_by_their_help(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    described(shell, "direnv-worktree "),
                    {
                        "enable": "enable automatic direnv preparation for linked worktrees",
                        "disable": "disable automatic direnv preparation for linked worktrees",
                        "post-checkout": "handle Git's post-checkout hook",
                        "prepare": "prepare a new linked worktree as the post-checkout hook does",
                    },
                )

    def test_completes_help_without_paths(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertIn("--help", candidates(shell, "direnv-worktree --"))
                for command in ("enable", "disable", "post-checkout", "prepare"):
                    self.assertEqual(
                        {"--help"}, candidates(shell, f"direnv-worktree {command} --")
                    )
                # zsh may offer options once no argument is left.
                self.assertEqual(
                    {
                        candidate
                        for candidate in candidates(shell, "direnv-worktree enable ")
                        if not candidate.startswith("-")
                    },
                    set(),
                )

    def test_prepare_completes_directories_only(self) -> None:
        with TemporaryDirectory(dir=PROJECT_ROOT) as directory:
            name = Path(directory).name
            for shell in SHELLS:
                with self.subTest(shell=shell):
                    self.assertIn(
                        f"{name}/",
                        candidates(shell, f"direnv-worktree prepare {name[:4]}"),
                    )
                    self.assertEqual(
                        candidates(shell, "direnv-worktree prepare README"), set()
                    )


if __name__ == "__main__":
    _ = unittest.main()
