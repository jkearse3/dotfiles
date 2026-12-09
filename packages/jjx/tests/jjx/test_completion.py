"""The fish and zsh completions, run in real shells against the installed jjx.

The installed jjx is the one on PATH, and its scripts are the ones
argparse-completions generated from ``jjx.cli.completion_parser``, so every
test checks the same candidates in each shell.
"""

from __future__ import annotations

import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from typing import final, override

from argparse_completions.testing import SHELLS, Shell, complete, installed_script
from jjx.cli import COMMANDS


def installed_share() -> Path:
    """Return the share folder beside the jjx on PATH."""
    executable = shutil.which("jjx")
    if executable is None:
        raise RuntimeError("jjx is not on PATH")
    return Path(executable).parent.parent / "share"


@final
class CompletionTests(unittest.TestCase):
    """Complete jjx command lines in a repository with a bookmark and remotes."""

    @override
    @classmethod
    def setUpClass(cls) -> None:
        cls.temporary = tempfile.TemporaryDirectory()
        cls.repository = Path(cls.temporary.name)
        for command in (
            ["jj", "git", "init", "."],
            ["jj", "bookmark", "create", "release", "-r", "@"],
            ["jj", "git", "remote", "add", "origin", "https://example.com/a.git"],
            ["jj", "git", "remote", "add", "upstream", "https://example.com/b.git"],
        ):
            _ = subprocess.run(
                command, cwd=cls.repository, check=True, capture_output=True
            )
        (cls.repository / "folder").mkdir()
        _ = (cls.repository / "notes.txt").write_text("")

    @override
    @classmethod
    def tearDownClass(cls) -> None:
        cls.temporary.cleanup()

    def described(self, shell: Shell, commandline: str) -> dict[str, str]:
        """Return what SHELL offers for COMMANDLINE, mapped to descriptions."""
        return complete(
            shell,
            installed_script(installed_share(), shell, "jjx"),
            commandline,
            cwd=self.repository,
        )

    def candidates(self, shell: Shell, commandline: str) -> set[str]:
        """Return what SHELL offers for COMMANDLINE, without descriptions."""
        return set(self.described(shell, commandline))

    def test_root_completes_groups_described_as_help_lists_them(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.described(shell, "jjx "),
                    {
                        "bookmark": "Commands for bookmarks",
                        "change": "Commands for changes",
                        "description": "Commands for descriptions",
                        "ensure": "Ensure a Git checkout has compatible jj state",
                        "pull": "Fetch, then rebase unpushed work onto what it sits on",
                        "workspace": "Commands for workspaces",
                        "worktree": "Commands for worktrees",
                    },
                )

    def test_every_command_has_its_cli_description(self) -> None:
        for shell in SHELLS:
            for command in COMMANDS:
                parent = " ".join(command.path[:-1])
                commandline = f"jjx {parent} " if parent != "" else "jjx "
                with self.subTest(shell=shell, command=command.prog):
                    self.assertEqual(
                        self.described(shell, commandline)[command.path[-1]],
                        command.description,
                    )

    def test_bookmark_completes_its_leaf_commands(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "jjx bookmark "),
                    {
                        "backup",
                        "current",
                        "default",
                        "land",
                        "nearest",
                        "previous",
                        "push",
                        "rebase",
                        "select",
                        "stacked",
                    },
                )

    def test_every_leaf_offers_its_described_options(self) -> None:
        expected_options = {
            "bookmark backup": {"--help", "--remote"},
            "bookmark current": {"--help"},
            "bookmark default": {"--help"},
            "bookmark land": {"--dry-run", "--forget", "--help", "--onto"},
            "bookmark nearest": {"--help"},
            "bookmark previous": {"--help"},
            "bookmark push": {
                "--allow-conflicts",
                "--allow-empty-description",
                "--allow-private",
                "--at-op",
                "--at-operation",
                "--color",
                "--config",
                "--config-file",
                "--debug",
                "--dry-run",
                "--help",
                "--ignore-immutable",
                "--ignore-working-copy",
                "--no-integrate-operation",
                "--no-pager",
                "--option",
                "--quiet",
                "--remote",
                "--repository",
            },
            "bookmark rebase": {"--help"},
            "bookmark select": {"--help"},
            "bookmark stacked": {"--help"},
            "change select": {"--help"},
            "description format": {
                "--body-width",
                "--dry-run",
                "--help",
                "--revision",
                "--subject-width",
            },
            "ensure": {"--dry-run", "--help"},
            "pull": {"--help"},
            "workspace add": {
                "--help",
                "--message",
                "--name",
                "--revision",
                "--sparse-patterns",
            },
            "workspace path": {"--help"},
            "workspace remove": {"--dry-run", "--help"},
            "worktree select": {"--help"},
        }
        push_selectors = {
            "--all",
            "--bookmark",
            "--change",
            "--deleted",
            "--named",
            "--revision",
            "--tag",
            "--tracked",
        }
        for shell in SHELLS:
            for leaf, expected in expected_options.items():
                with self.subTest(shell=shell, leaf=leaf):
                    options = {
                        option: description
                        for option, description in self.described(
                            shell, f"jjx {leaf} --"
                        ).items()
                        if option.startswith("--")
                    }
                    self.assertEqual(set(options), expected)
                    self.assertTrue(all(options.values()), options)
            with self.subTest(shell=shell, leaf="bookmark push"):
                self.assertFalse(
                    push_selectors & self.candidates(shell, "jjx bookmark push --")
                )

    def test_consumed_positionals_stop_completing(self) -> None:
        for shell in SHELLS:
            for commandline in (
                "jjx bookmark nearest @ ",
                "jjx bookmark rebase main ",
                "jjx bookmark land @ ",
                "jjx bookmark land --dry-run @- ",
            ):
                with self.subTest(shell=shell, commandline=commandline):
                    self.assertNotIn("@", self.candidates(shell, commandline))
            with self.subTest(shell=shell, commandline="jjx ensure . "):
                self.assertNotIn("notes.txt", self.candidates(shell, "jjx ensure . "))

    def test_revisions_and_bookmarks_complete_from_jj(self) -> None:
        revisions = {"@", "@-", "release"}
        for shell in SHELLS:
            with self.subTest(shell=shell):
                for commandline in (
                    "jjx bookmark land ",
                    "jjx bookmark land -o release ",
                    "jjx bookmark nearest ",
                    "jjx bookmark rebase ",
                    "jjx description format -r ",
                    "jjx workspace add -r ",
                ):
                    self.assertEqual(self.candidates(shell, commandline), revisions)
                self.assertEqual(
                    self.described(shell, "jjx bookmark land ")["@-"],
                    "Parent revision",
                )
                for onto in ("--onto", "-o"):
                    self.assertEqual(
                        self.candidates(shell, f"jjx bookmark land {onto} "),
                        {"release"},
                    )
                self.assertEqual(
                    self.candidates(shell, "jjx bookmark backup "), {"release"}
                )

    def test_remotes_and_choices_complete(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                for command in ("bookmark push", "bookmark backup"):
                    self.assertEqual(
                        self.candidates(shell, f"jjx {command} --remote "),
                        {"origin", "upstream"},
                    )
                self.assertEqual(
                    self.candidates(shell, "jjx workspace add --sparse-patterns "),
                    {"copy", "full", "empty"},
                )
                self.assertEqual(
                    self.candidates(shell, "jjx bookmark push --color "),
                    {"always", "never", "debug", "auto"},
                )

    def test_paths_use_the_shells_own_completion(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                for commandline in ("jjx workspace add ", "jjx workspace remove "):
                    self.assertIn("folder/", self.candidates(shell, commandline))
                    self.assertNotIn("notes.txt", self.candidates(shell, commandline))
                for commandline in (
                    "jjx ensure ",
                    "jjx bookmark push -R ",
                    "jjx bookmark push --config-file ",
                ):
                    self.assertIn("notes.txt", self.candidates(shell, commandline))


if __name__ == "__main__":
    _ = unittest.main()
