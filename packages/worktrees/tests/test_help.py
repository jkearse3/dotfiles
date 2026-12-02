"""The help worktrees and each of its commands print."""

from __future__ import annotations

from pathlib import Path
from typing import final

from .support import CLI, WorktreesTestCase

COMMANDS = (
    ("new",),
    ("open",),
    ("rename",),
    ("list",),
    ("reset",),
    ("close",),
    ("remove",),
    ("repo",),
    ("repo", "add"),
    ("repo", "rename"),
    ("repo", "remove"),
    ("repo", "list"),
    ("repo", "migrate"),
    ("help",),
)


@final
class HelpTests(WorktreesTestCase):
    def help_of(self, *command: str) -> str:
        """Return COMMAND's help with every run of whitespace made one space."""
        return " ".join(self.run_ok(*command, "--help").stdout.split())

    def test_every_command_prints_help_however_asked(self) -> None:
        for command in COMMANDS:
            with self.subTest(command=command):
                help_text = self.run_ok(*command, "--help").stdout

                self.assertIn(f"Usage:\n  worktrees {' '.join(command)}", help_text)
                self.assertEqual(self.run_ok(*command, "-h").stdout, help_text)
                self.assertEqual(self.run_ok("help", *command).stdout, help_text)

    def test_worktrees_alone_prints_its_help_listing_commands_in_order(self) -> None:
        help_text = self.run_ok().stdout
        listed = help_text.split("Available Commands:\n")[1].split("\n\n")[0]

        self.assertEqual(help_text, self.run_ok("--help").stdout)
        self.assertEqual(self.run_ok("help").stdout, help_text)
        self.assertEqual(
            [line.split()[0] for line in listed.splitlines()],
            [
                "new",
                "open",
                "rename",
                "list",
                "reset",
                "close",
                "remove",
                "repo",
                "help",
            ],
        )
        self.assertNotIn("completion", help_text)

    def test_descriptions_wrap_at_80_columns(self) -> None:
        for command in ((), ("repo", "add"), ("repo", "migrate"), ("open",)):
            with self.subTest(command=command):
                description = self.run_ok(*command, "--help").stdout.split("Usage:")[0]

                self.assertTrue(description.strip())
                for line in description.splitlines():
                    self.assertLessEqual(len(line), 80, line)

    def test_help_names_the_apps_it_looks_in(self) -> None:
        help_text = self.help_of()

        self.assertIn(
            "Reusable jj worktrees, opened in Rex sessions and Herdr spaces.", help_text
        )
        self.assertIn(
            "show a worktree in Rex or Herdr, creating its Rex session or Herdr space there if needed",
            help_text,
        )
        self.assertIn("its Rex sessions and Herdr spaces stay", help_text)
        self.assertIn(
            "close every Rex session and Herdr space a worktree is open in;", help_text
        )
        self.assertIn(
            "refuses while it is open in Rex or Herdr, programs run in it, or it has unsaved work",
            help_text,
        )
        self.assertIn(
            "Only the worktrees of registered repositories are managed", help_text
        )
        self.assertIn(
            "A worktree's label is REPO/NAME, REPO being its repository's registered name.",
            help_text,
        )
        self.assertIn(
            "The registry is $XDG_CONFIG_HOME/worktrees/repositories.json (~/.config when unset), "
            + 'shaped {"repositories": {"REPO": {"path": "~/main/checkout"}}}',
            help_text,
        )

    def test_help_lists_positional_arguments_with_their_help(self) -> None:
        self.assertIn(
            "Arguments: WORKTREE NAME in the current repository, or REPO/NAME as "
            + "worktrees list shows it; omit to pick with fzf",
            self.help_of("open"),
        )
        self.assertIn("worktrees open [WORKTREE] [flags]", self.help_of("open"))
        self.assertIn("worktrees rename [OLD] NEW [flags]", self.help_of("rename"))
        self.assertIn(
            "Arguments: NAME the worktree's name, one path component",
            self.help_of("new"),
        )
        self.assertIn(
            "Arguments: PATH its main checkout, one of its worktrees, or a folder inside "
            + "either (default: the current directory)",
            self.help_of("repo", "add"),
        )
        self.assertNotIn("Arguments:", self.help_of("list"))

    def test_repo_help_describes_names_and_migrate(self) -> None:
        add = self.help_of("repo", "add")
        migrate = self.help_of("repo", "migrate")

        self.assertIn(
            "--name NAME register it under NAME, one path component that does not start with -",
            add,
        )
        self.assertIn("(default: its main checkout's folder name)", add)
        self.assertIn(
            "When NAME is registered for a folder that no longer exists, that entry moves to this repository",
            add,
        )
        self.assertIn(
            "convert the old registry to repositories.json, and relabel sessions and spaces",
            self.help_of("repo"),
        )
        self.assertIn(
            "each named after its folder, or <parent folder>-<folder> when an earlier one took that name",
            migrate,
        )
        self.assertIn("is relabelled to its label, such as x/fix, in place", migrate)
        self.assertIn(
            "say what migrate would register and relabel, and do nothing", migrate
        )
        self.assertIn(
            "print only the names, one per line", self.help_of("repo", "list")
        )

    def test_command_help_names_each_apps_own_noun(self) -> None:
        self.assertIn(
            "--app APP close only APP's sessions or spaces; repeat for several (default: every app; rex, herdr)",
            self.help_of("close"),
        )
        self.assertIn(
            "--app APP show it in APP; repeat for several (default: the app this runs in; rex, herdr)",
            self.help_of("open"),
        )
        self.assertIn("--base REV the revision REV to start on", self.help_of("new"))
        self.assertIn(
            'lists an {"app", "id"} object per Rex session or Herdr space it is open in',
            self.help_of("list"),
        )
        self.assertIn(
            "its worktrees and their Rex sessions and Herdr spaces stay, unmanaged",
            self.help_of("repo"),
        )

    def test_a_command_line_that_cannot_be_used_points_to_the_commands_help(
        self,
    ) -> None:
        for arguments, message, command in (
            (("lst",), 'unknown command "lst"; did you mean list?', ""),
            (("new",), "missing NAME", " new"),
            (("repo", "rename", "a"), "missing NEW", " repo rename"),
            (("open", "a", "b"), 'unexpected argument "b"', " open"),
            (("help", "bogus"), 'unknown command "bogus"', " help"),
            (("--help", "--bogus"), "unknown flag: --bogus", ""),
            (("new", "--base"), "flag needs an argument: --base", " new"),
            (
                ("completion", "zsh", "extra"),
                'unexpected argument "extra"',
                " completion zsh",
            ),
        ):
            with self.subTest(arguments=arguments):
                result = self.run_cli(*arguments)

                self.assertEqual(result.returncode, 2)
                self.assertEqual(result.stdout, "")
                self.assertEqual(
                    result.stderr,
                    f"worktrees: {message}\nRun 'worktrees{command} --help' for usage.\n",
                )

    def test_hidden_completion_command_prints_the_installed_scripts(self) -> None:
        share = Path(CLI).parent.parent / "share"

        for shell, installed in (
            ("fish", share / "fish" / "vendor_completions.d" / "worktrees.fish"),
            ("zsh", share / "zsh" / "site-functions" / "_worktrees"),
        ):
            with self.subTest(shell=shell):
                script = self.run_ok("completion", shell).stdout

                self.assertIn("__complete", script)
                self.assertEqual(script, installed.read_text())
