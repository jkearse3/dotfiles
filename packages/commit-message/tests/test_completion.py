"""The fish and zsh completions, run in real shells against the installed
commit-message.

The installed commit-message is the one on PATH, and its scripts are the ones
argparse-completions generated from its parser.
"""

from __future__ import annotations

import shutil
import tempfile
import unittest
from pathlib import Path
from typing import final

from argparse_completions.testing import SHELLS, Shell, complete, installed_script


def described(shell: Shell, commandline: str) -> dict[str, str]:
    """Return what SHELL offers for COMMANDLINE, mapped to descriptions."""
    executable = shutil.which("commit-message")
    if executable is None:
        raise RuntimeError("commit-message is not on PATH")
    share = Path(executable).parent.parent / "share"
    with tempfile.TemporaryDirectory() as directory:
        return complete(
            shell,
            installed_script(share, shell, "commit-message"),
            commandline,
            cwd=Path(directory),
        )


@final
class CompletionTests(unittest.TestCase):
    def test_completes_subcommands_described_by_their_parsers(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    described(shell, "commit-message "),
                    {
                        "format": "Mechanically format a commit description read from stdin.",
                        "validate": "Validate a commit description read from stdin.",
                    },
                )

    def test_completes_each_subcommands_options_with_their_help(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    described(shell, "commit-message format --")["--body-width"],
                    "maximum body/footer line width in characters (default: 72)",
                )
                options = described(shell, "commit-message validate --")
                self.assertEqual(
                    options["--subject-width"],
                    "maximum subject width in characters (default: 72)",
                )
                self.assertTrue(
                    {
                        "--body-width",
                        "--conventional",
                        "--require-body",
                        "--require-footer",
                    }
                    <= options.keys()
                )


if __name__ == "__main__":
    _ = unittest.main()
