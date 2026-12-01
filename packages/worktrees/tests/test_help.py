"""The help worktrees and each of its commands print."""

from __future__ import annotations

from typing import final

from .support import WorktreesTestCase


@final
class HelpTests(WorktreesTestCase):
    def test_every_command_prints_help(self) -> None:
        # argparse formats a command's help only when asked, so a help string
        # it cannot format fails here rather than for a user.
        for command in (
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
        ):
            with self.subTest(command=command):
                self.assertIn(
                    "usage: worktrees", self.run_ok(*command, "--help").stdout
                )

    def test_help_names_the_apps_it_looks_in(self) -> None:
        # argparse wraps help to the terminal width.
        help_text = " ".join(self.run_ok("--help").stdout.split())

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

    def test_repo_help_describes_names_and_migrate(self) -> None:
        def help_of(*command: str) -> str:
            # Wide, so argparse breaks no line inside a hyphenated word.
            return " ".join(
                self.run_ok(*command, "--help", COLUMNS="1000").stdout.split()
            )

        add = help_of("repo", "add")
        migrate = help_of("repo", "migrate")

        self.assertIn("--name NAME the name to register it under", add)
        self.assertIn("(default: its main checkout's folder name)", add)
        self.assertIn(
            "When NAME is registered for a folder that no longer exists, that entry moves to this repository",
            add,
        )
        self.assertIn(
            "convert the old registry to repositories.json, and relabel sessions and spaces",
            help_of("repo"),
        )
        self.assertIn(
            "each named after its folder, or <parent folder>-<folder> when an earlier one took that name",
            migrate,
        )
        self.assertIn("is relabelled to its label, such as x/fix, in place", migrate)
        self.assertIn(
            "--dry-run say what migrate would register and relabel, and do nothing",
            migrate,
        )
        self.assertIn("--names print only the names", help_of("repo", "list"))

    def test_command_help_names_each_apps_own_noun(self) -> None:
        def help_of(*command: str) -> str:
            return " ".join(self.run_ok(*command, "--help").stdout.split())

        self.assertIn(
            "close only APP's sessions or spaces; repeat for several (default: every app; rex, herdr)",
            help_of("close"),
        )
        self.assertIn("(default: the app this runs in; rex, herdr)", help_of("open"))
        self.assertIn(
            'lists an {"app", "id"} object per Rex session or Herdr space it is open in',
            help_of("list"),
        )
        self.assertIn(
            "its worktrees and their Rex sessions and Herdr spaces stay, unmanaged",
            help_of("repo"),
        )
