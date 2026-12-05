"""argparse-completions run on fixture programs, completed in real fish and zsh."""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from typing import final, override

from argparse_completions.testing import SHELLS, Shell, complete

TESTS = Path(__file__).resolve().parent
FIXTURE = "fixtures.program"

# Commands the fixture's Lines sources run; each records its call in $FX_LOG.
STUBS = {
    "fx-list": "printf 'one\\tfirst one\\ntwo\\nshared\\tfrom lines\\ntwo\\n'",
    "fx-remotes": "printf 'origin git@example.com:a.git\\nupstream https://example.com/b\\n'",
    "fx-failing": "printf 'should-not-show\\n'; exit 1",
}


def generate(ref: str, out: Path) -> subprocess.CompletedProcess[str]:
    """Run argparse-completions on REF, naming the command fx, into OUT."""
    return subprocess.run(
        [
            sys.executable,
            "-m",
            "argparse_completions",
            ref,
            "--name",
            "fx",
            "--out",
            str(out),
            "--path",
            str(TESTS),
        ],
        cwd=TESTS / "fixtures",
        check=False,
        capture_output=True,
        text=True,
    )


def attached(shell: Shell, option: str, value: str) -> str:
    """The candidate SHELL offers for VALUE typed as ``OPTION=VALUE``: fish
    replaces the whole word, while zsh inserts after ``OPTION=``."""
    return f"{option}={value}" if shell == "fish" else value


@final
class GenerationTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        self.out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.out)

    def test_writes_both_scripts(self) -> None:
        result = generate(f"{FIXTURE}:completion_parser", self.out / "new")

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            sorted(path.name for path in (self.out / "new").iterdir()),
            ["_fx", "fx.fish"],
        )
        self.assertTrue(
            (self.out / "new" / "_fx").read_text().startswith("#compdef fx\n")
        )

    def test_output_is_byte_identical_across_runs(self) -> None:
        for run in ("first", "second"):
            result = generate(f"{FIXTURE}:completion_parser", self.out / run)
            self.assertEqual(result.returncode, 0, result.stderr)

        for name in ("fx.fish", "_fx"):
            self.assertEqual(
                (self.out / "first" / name).read_bytes(),
                (self.out / "second" / name).read_bytes(),
            )

    def test_loads_a_file_by_path_without_running_its_main(self) -> None:
        result = generate("file_program.py:completion_parser", self.out)

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("verbose", (self.out / "fx.fish").read_text())

    def test_failures_name_their_cause_and_write_nothing(self) -> None:
        cases = {
            "no-colon": "is not MODULE:FUNCTION",
            "fixtures.no_such_module:completion_parser": "No module named",
            f"{FIXTURE}:no_such_function": "has no function no_such_function",
            f"{FIXTURE}:returns_nothing": "returned NoneType, not an argparse.ArgumentParser",
            f"{FIXTURE}:missing_argument": "command 'alpha' has no argument '--no-such-option'",
            f"{FIXTURE}:colliding_options": (
                "option --json takes a value in command 'two' but is a flag in command 'one'"
            ),
        }
        for ref, cause in cases.items():
            with self.subTest(ref=ref):
                result = generate(ref, self.out)

                self.assertEqual(result.returncode, 1)
                self.assertTrue(
                    result.stderr.startswith("argparse-completions: "), result.stderr
                )
                self.assertIn(cause, result.stderr)
                self.assertEqual(list(self.out.iterdir()), [])


@final
class CompletionTests(unittest.TestCase):
    @override
    @classmethod
    def setUpClass(cls) -> None:
        cls.root = Path(tempfile.mkdtemp()).resolve()
        result = generate(f"{FIXTURE}:completion_parser", cls.root / "scripts")
        if result.returncode != 0:
            raise RuntimeError(result.stderr)

        bin_folder = cls.root / "bin"
        bin_folder.mkdir()
        for name, body in STUBS.items():
            stub = bin_folder / name
            _ = stub.write_text(f'#!/bin/sh\necho {name} >> "$FX_LOG"\n{body}\n')
            stub.chmod(0o755)

        cls.cwd = cls.root / "work"
        for folder in ("folder", ".hidden", "home/project"):
            (cls.cwd / folder).mkdir(parents=True)
        _ = (cls.cwd / "notes.txt").write_text("")
        cls.env = {
            **os.environ,
            "PATH": f"{bin_folder}{os.pathsep}{os.environ['PATH']}",
            "HOME": str(cls.cwd / "home"),
        }

    @override
    @classmethod
    def tearDownClass(cls) -> None:
        shutil.rmtree(cls.root)

    @override
    def setUp(self) -> None:
        self.log = self.root / "calls.log"
        self.log.unlink(missing_ok=True)

    def candidates(self, shell: Shell, commandline: str) -> dict[str, str]:
        script = self.root / "scripts" / ("fx.fish" if shell == "fish" else "_fx")
        return complete(
            shell,
            script,
            commandline,
            cwd=self.cwd,
            env={**self.env, "FX_LOG": str(self.log)},
        )

    def calls(self) -> list[str]:
        return self.log.read_text().split() if self.log.exists() else []

    def test_subcommands_are_described_by_help_else_description(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "fx "),
                    {
                        "alpha": "the alpha command",
                        "beta": "beta has only a description",
                        "gamma": "nested commands",
                    },
                )
                self.assertEqual(
                    self.candidates(shell, "fx gamma "),
                    {"delta": "the delta command ünïcode"},
                )

    def test_a_subcommand_without_help_still_completes_its_options(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertIn("--json", self.candidates(shell, "fx beta --"))

    def test_options_are_offered_once_a_word_starts_with_a_dash(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                options = self.candidates(shell, "fx alpha -")

                self.assertEqual(options["--help"], "show this help message and exit")
                self.assertEqual(
                    options["--app"], 'the app\'s name: "quoted" and $dollar'
                )
                self.assertEqual(
                    options["--dry-run"],
                    "change nothing, a description long enough that an 80-column"
                    " terminal would cut it short before its end",
                )
                self.assertNotIn("--hidden", options)
                self.assertNotIn("--dry-run", self.candidates(shell, "fx alpha "))

    def test_option_values_come_from_choices_verbatim(self) -> None:
        for shell in SHELLS:
            for commandline in ("fx alpha --app ", "fx alpha --app rex --app "):
                with self.subTest(shell=shell, commandline=commandline):
                    self.assertEqual(
                        set(self.candidates(shell, commandline)), {"rex", "it's", "x$y"}
                    )

    def test_positionals_fill_in_order(self) -> None:
        expected = {
            "fixed": "a fixed one",
            "shared": "from values",
            "one": "first one",
            "two": "target to use",
        }
        for shell in SHELLS:
            for commandline in (
                "fx alpha ",
                "fx alpha --app rex ",
                "fx alpha --app=rex ",
            ):
                with self.subTest(shell=shell, commandline=commandline):
                    self.assertEqual(self.candidates(shell, commandline), expected)
            with self.subTest(shell=shell, commandline="fx alpha one "):
                # EXTRA has no source, and neither shell falls back to files.
                self.assertFalse(
                    any(
                        not value.startswith("-")
                        for value in self.candidates(shell, "fx alpha one ")
                    )
                )

    def test_lines_take_first_words_and_skip_failing_commands(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "fx alpha --remote "),
                    {"origin": "remote to use", "upstream": "remote to use"},
                )

    def test_values_attached_with_equals_complete_from_their_sources(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "fx alpha --remote="),
                    {
                        attached(shell, "--remote", "origin"): "remote to use",
                        attached(shell, "--remote", "upstream"): "remote to use",
                    },
                )
                self.assertEqual(
                    set(self.candidates(shell, "fx beta --into=")),
                    {
                        attached(shell, "--into", "folder/"),
                        attached(shell, "--into", "home/"),
                    },
                )

    def test_directories_and_files_use_the_shells_own_completion(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    set(self.candidates(shell, "fx beta ")), {"folder/", "home/"}
                )
                self.assertEqual(
                    set(self.candidates(shell, "fx beta .h")), {".hidden/"}
                )
                # Only notes.txt matches, and it is not a folder.
                self.assertEqual(set(self.candidates(shell, "fx beta no")), set())
                self.assertEqual(
                    set(self.candidates(shell, "fx beta ~/pr")), {"~/project/"}
                )
                self.assertIn("notes.txt", self.candidates(shell, "fx gamma delta "))

    def test_completes_the_command_after_a_separator(self) -> None:
        for shell in SHELLS:
            for prefix in ("true; ", "true && ", "VAR=1 "):
                with self.subTest(shell=shell, prefix=prefix):
                    self.assertEqual(
                        set(self.candidates(shell, f"{prefix}fx gamma ")), {"delta"}
                    )
        self.assertEqual(set(self.candidates("zsh", "time fx gamma ")), {"delta"})

    def test_only_a_pending_lines_source_runs_a_command(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                # fish also runs a pending positional's completer on an
                # option's word, such as --app=, which is not its value.
                for commandline in (
                    "fx ",
                    "fx alpha -",
                    "fx alpha --",
                    "fx alpha --app ",
                    "fx alpha --app=",
                    "fx alpha --dry-run=",
                ):
                    _ = self.candidates(shell, commandline)
                self.assertEqual(self.calls(), [])

                _ = self.candidates(shell, "fx alpha ")
                self.assertEqual(self.calls(), ["fx-list"])
                self.log.unlink()


if __name__ == "__main__":
    _ = unittest.main()
