"""The fish and zsh completions, run in real shells against the installed worktrees on PATH."""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from typing import final, override

PROJECT_ROOT = Path(__file__).resolve().parent.parent
FISH_COMPLETION = PROJECT_ROOT / "completions" / "worktrees.fish"
ZSH_COMPLETION = PROJECT_ROOT / "completions" / "_worktrees"


@final
class CompletionTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        # Resolved, so paths the CLI resolves compare equal on macOS's /var -> /private/var.
        self.root = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.root)
        home = self.root / "home"
        # Worktrees are found by their .jj directories alone, so these need no jj.
        for worktree in ("proj/a1", "proj/a2", "other/b1"):
            (home / ".worktrees" / worktree / ".jj").mkdir(parents=True)
        self.env = {
            **os.environ,
            "HOME": str(home),
            "JJ_USER": "Test User",
            "JJ_EMAIL": "test@example.com",
        }
        # The current repository, whose worktrees jjx workspace path places under proj.
        self.repo = home / "proj"
        self.repo.mkdir()
        _ = subprocess.run(["jj", "git", "init"], cwd=self.repo, env=self.env, check=True, capture_output=True)

    def fish_candidates(self, commandline: str, *, cwd: Path | None = None) -> set[str]:
        result = subprocess.run(
            [
                "fish",
                "--no-config",
                "-c",
                "set -g fish_complete_path; source $argv[1]; complete -C $argv[2]",
                str(FISH_COMPLETION),
                commandline,
            ],
            cwd=cwd if cwd is not None else self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        )
        return {line.partition("\t")[0] for line in result.stdout.splitlines() if line != ""}

    def zsh_lines(self, *words: str) -> list[str]:
        """Source the zsh completion with WORDS as the command line, completing its last word.

        _arguments and _describe print their arguments, and compadd the
        candidates it is given, so the result shows what each word offers.
        """
        script = (
            "function _arguments { print -rl -- $@; }; "
            "function _describe { print -rl -- ${(P)2}; }; "
            "function compadd { shift; print -rl -- ${(P)1}; }; "
            'typeset -a words; words=("${@:2}"); CURRENT=$#words; source $1'
        )
        result = subprocess.run(
            ["zsh", "-f", "-c", script, "completion-test", str(ZSH_COMPLETION), *words],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        )
        return result.stdout.splitlines()

    # fish

    def test_fish_completes_subcommands(self) -> None:
        self.assertEqual(self.fish_candidates("worktrees "), {"new", "open", "list", "reset", "close", "remove"})

    def test_fish_completes_bare_names_and_labels_inside_a_repository(self) -> None:
        expected = {"a1", "a2", "proj/a1", "proj/a2", "other/b1"}

        self.assertEqual(self.fish_candidates("worktrees open "), expected)
        self.assertEqual(self.fish_candidates("worktrees reset --dry-run "), expected)
        self.assertEqual(self.fish_candidates("worktrees close "), expected)
        self.assertEqual(self.fish_candidates("worktrees remove "), expected)

    def test_fish_completes_worktrees_after_an_app(self) -> None:
        expected = {"a1", "a2", "proj/a1", "proj/a2", "other/b1"}

        for command in ("open", "close"):
            with self.subTest(command=command):
                self.assertEqual(self.fish_candidates(f"worktrees {command} --app rex "), expected)
                self.assertEqual(self.fish_candidates(f"worktrees {command} --app rex --app rex "), expected)
                self.assertEqual(self.fish_candidates(f"worktrees {command} --app=rex "), expected)
                self.assertNotIn("a2", self.fish_candidates(f"worktrees {command} --app rex a1 "))

    def test_fish_completes_only_labels_outside_a_repository(self) -> None:
        self.assertEqual(
            self.fish_candidates("worktrees open ", cwd=self.root), {"proj/a1", "proj/a2", "other/b1"}
        )

    def test_fish_stops_completing_worktrees_once_one_is_given(self) -> None:
        self.assertNotIn("a2", self.fish_candidates("worktrees open a1 "))
        self.assertNotIn("a2", self.fish_candidates("worktrees reset a1 "))
        self.assertNotIn("a2", self.fish_candidates("worktrees close a1 "))
        self.assertNotIn("a2", self.fish_candidates("worktrees remove a1 "))

    def test_fish_completes_each_subcommands_options(self) -> None:
        self.assertIn("--base", self.fish_candidates("worktrees new --"))
        self.assertNotIn("--app", self.fish_candidates("worktrees new --"))
        for command in ("open", "close"):
            with self.subTest(command=command):
                self.assertIn("--app", self.fish_candidates(f"worktrees {command} --"))
                self.assertEqual(self.fish_candidates(f"worktrees {command} --app "), {"rex"})
        self.assertTrue({"--json", "--names"} <= self.fish_candidates("worktrees list --"))
        self.assertNotIn("--names", self.fish_candidates("worktrees list --json --"))
        self.assertIn("--dry-run", self.fish_candidates("worktrees reset --"))
        self.assertIn("--dry-run", self.fish_candidates("worktrees close --"))
        self.assertIn("--dry-run", self.fish_candidates("worktrees remove --"))

    def test_fish_completes_base_revisions_and_bookmarks(self) -> None:
        for command in (["jj", "git", "init", "."], ["jj", "bookmark", "create", "stack-me", "-r", "@"]):
            _ = subprocess.run(command, cwd=self.root, env=self.env, check=True, capture_output=True)

        candidates = self.fish_candidates("worktrees new a3 --base ", cwd=self.root)

        self.assertTrue({"trunk()", "@", "@-", "stack-me"} <= candidates)

    # zsh

    def test_zsh_completes_subcommands(self) -> None:
        lines = self.zsh_lines("worktrees", "")

        self.assertEqual([line.partition(":")[0] for line in lines], ["new", "open", "list", "reset", "close", "remove"])

    def test_zsh_declares_each_subcommands_arguments(self) -> None:
        for words, expected in (
            (("new", ""), ["--base[revision to start on]:revision:_worktrees_revisions"]),
            (("open", ""), ["*--app[show it in this terminal app]:app:(rex)"]),
            (("close", ""), ["*--app[close only this terminal app's sessions]:app:(rex)"]),
            (("open", ""), ["1:worktree:_worktrees_names"]),
            (("list", ""), ["(--names)--json[print a JSON array]", "(--json)--names[print only WORKTREE arguments]"]),
            (("reset", ""), ["--dry-run[say what reset would do]", "1:worktree:_worktrees_names"]),
            (("close", ""), ["--dry-run[say what close would close]", "1:worktree:_worktrees_names"]),
            (("remove", ""), ["--dry-run[check what remove would delete]", "1:worktree:_worktrees_names"]),
        ):
            with self.subTest(command=words[0]):
                lines = self.zsh_lines("worktrees", *words)
                for spec in expected:
                    self.assertIn(spec, lines)

    def test_zsh_worktree_candidates_come_from_list_names(self) -> None:
        script = (
            "function _arguments { :; }; function _describe { :; }; "
            "function compadd { shift; print -rl -- ${(P)1}; }; "
            "typeset -a words; words=(worktrees ''); CURRENT=2; source $1; _worktrees_names"
        )
        result = subprocess.run(
            ["zsh", "-f", "-c", script, "completion-test", str(ZSH_COMPLETION)],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        )

        self.assertEqual(result.stdout.splitlines(), ["a1", "a2", "other/b1", "proj/a1", "proj/a2"])


if __name__ == "__main__":
    _ = unittest.main()
