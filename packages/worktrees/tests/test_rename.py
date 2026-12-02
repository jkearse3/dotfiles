"""rename: renaming a worktree and the surfaces it is open in."""

from __future__ import annotations

import json
import shlex
import shutil
import subprocess
from typing import final

from .support import (
    CLI_CLIENT,
    LOCAL_APP,
    REMOTE_APP,
    UNRELATED_SESSION,
    WorktreesTestCase,
)


@final
class RenameTests(WorktreesTestCase):
    def test_rename_renames_the_workspace_and_every_session_and_space_keeping_the_folder(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        session_ids = [
            session["session_id"]
            for session in self.sessions()
            if session["label"] == self.label
        ]
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:dup", "label": self.label},
            ],
            clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT],
        )
        git_worktrees = self.git_worktrees()
        new_label = f"{self.repo_name}/nice"

        result = self.run_ok("rename", "a1", "nice")

        self.assertEqual(
            result.stdout,
            f"Renamed {self.label} to {new_label}, with 2 Rex sessions and 1 Herdr space; "
            + f"its folder stays ~/.worktrees/{self.repo_folder}/a1\n",
        )
        self.assertEqual(
            [(worktree["label"], worktree["path"]) for worktree in self.ls_json()],
            [(new_label, str(self.worktree))],
        )
        self.assertEqual(
            self.sessions(),
            [
                UNRELATED_SESSION,
                *(
                    {"session_id": session_id, "label": new_label}
                    for session_id in session_ids
                ),
                {"session_id": "session:dup", "label": new_label},
            ],
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), (space_id, new_label)],
        )
        self.assertEqual(self.git_worktrees(), git_worktrees)
        self.assertTrue((self.worktree / "tracked").exists())
        listed = self.run_ok("list").stdout.splitlines()[1]
        self.assertEqual(listed.split()[:2], [new_label, "free"])
        self.assertIn("Rex (2), Herdr", listed)

    def test_rename_open_in_no_app_says_so(self) -> None:
        _ = self.run_ok("new", "a1")

        result = self.run_ok("rename", self.label, "nice", cwd=self.root)

        self.assertEqual(
            result.stdout,
            f"Renamed {self.label} to {self.repo_name}/nice; no session or space was renamed; "
            + f"its folder stays ~/.worktrees/{self.repo_folder}/a1\n",
        )

    def test_rename_without_a_herdr_window_says_nothing_about_herdr(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "a1", "nice", HERDR_STUB_NO_WINDOW="1")

        self.assertIn(", with 1 Rex session; its folder stays", result.stdout)
        self.assertNotIn("Herdr", result.stdout + result.stderr)

    def test_rename_keeps_sessions_already_labelled_with_the_new_name(self) -> None:
        self.new_worktree()
        new_label = f"{self.repo_name}/nice"
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:left", "label": new_label},
            ],
            clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT],
        )

        result = self.run_ok("rename", "a1", "nice")

        self.assertIn(
            f", with 1 Rex session; 1 Rex session already named {new_label} now belongs to it;",
            result.stdout,
        )
        self.assertNotIn(
            ["session", "rename", "session:left", new_label], self.rex_calls()
        )
        self.assertEqual(
            sum(session["label"] == new_label for session in self.sessions()), 2
        )

    def test_rename_to_its_own_name_changes_nothing(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "a1", "a1")

        self.assertEqual(
            result.stdout, f"{self.label} already has that name; nothing to rename\n"
        )
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])

    def test_rename_refuses_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("new", "a2")
        _ = self.run_ok("new", "gone")
        shutil.rmtree(self.worktree.parent / "gone")
        sessions = self.sessions()

        refused_names = [
            (
                ("a1", "a/b"),
                "the name must be one path component that does not start with -",
            ),
            (
                ("a1", "--", "-x"),
                "the name must be one path component that does not start with -",
            ),
            (
                ("a1", "default"),
                "default names this repository's main checkout; choose another name",
            ),
            (
                ("a1", "a2"),
                f"{self.repo_name}/a2 already exists; open it with: worktrees open {self.repo_name}/a2",
            ),
            (("a1", "gone"), "jj still records workspace gone, but its folder"),
        ]
        results: list[tuple[tuple[str, ...], subprocess.CompletedProcess[str], str]] = [
            (arguments, self.run_cli("rename", *arguments), message)
            for arguments, message in refused_names
        ]
        results.append(
            (
                ("REX_STUB_DOWN",),
                self.run_cli("rename", "a1", "nice", REX_STUB_DOWN="1"),
                "could not connect to the Rex server",
            )
        )
        results.append(
            (
                ("HERDR_STUB_BROKEN",),
                self.run_cli("rename", "a1", "nice", HERDR_STUB_BROKEN="1"),
                "herdr-app ls failed: the window did not answer",
            )
        )

        for case, result, message in results:
            with self.subTest(case=case):
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(message, result.stderr)
        self.assertEqual(
            sorted(self.workspace_names()), ["a1", "a2", "default", "gone"]
        )
        self.assertEqual(self.sessions(), sessions)
        self.assertIn(
            f"jj -R {self.repo} workspace forget gone",
            self.run_cli("rename", "a1", "gone").stderr,
        )

        with_blank_id = [*sessions, {"session_id": "", "label": self.label}]
        self.set_rex(
            sessions=with_blank_id, clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT]
        )
        spaces = self.herdr_spaces()
        blank_id = self.run_cli("rename", "a1", "nice")
        self.assertEqual(blank_id.returncode, 1, blank_id.stdout)
        self.assertIn(
            f"Rex listed a session {self.label} without an ID", blank_id.stderr
        )
        self.assertEqual(
            sorted(self.workspace_names()), ["a1", "a2", "default", "gone"]
        )
        self.assertEqual(self.sessions(), with_blank_id)
        self.assertEqual(self.herdr_spaces(), spaces)

        unparsed = self.run_cli("rename", "a1", "-x")
        self.assertEqual(unparsed.returncode, 2)
        self.assertEqual(
            unparsed.stderr,
            "worktrees: unknown shorthand flag: 'x' in -x\n"
            + "Run 'worktrees rename --help' for usage.\n",
        )

    def test_rename_checks_the_new_name_in_the_worktrees_own_repository(self) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("new", "a2")
        other = self.root / "other"
        _ = subprocess.run(
            ["jj", "git", "init", str(other)],
            env=self.env,
            check=True,
            capture_output=True,
        )
        _ = self.run_ok("repo", "add", cwd=other)

        taken = self.run_cli("rename", self.label, "a2", cwd=other)
        renamed = self.run_ok("rename", self.label, "nice", cwd=other)

        self.assertEqual(taken.returncode, 1)
        self.assertIn(f"{self.repo_name}/a2 already exists", taken.stderr)
        self.assertIn(f"Renamed {self.label} to {self.repo_name}/nice", renamed.stdout)
        self.assertIn("nice", self.workspace_names())

    def test_rename_reports_a_space_that_kept_the_old_label_with_the_command_that_renames_it(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        new_label = f"{self.repo_name}/nice"

        result = self.run_cli("rename", "a1", "nice", HERDR_STUB_FAIL_RENAME="1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"Renamed {self.label} to {new_label}, with 1 Rex session;", result.stdout
        )
        command = shlex.join(
            [
                "herdr-app",
                "do",
                "space.rename",
                json.dumps({"id": space_id, "name": new_label}, separators=(",", ":")),
            ]
        )
        self.assertIn(f"1 Herdr space kept the label {self.label}", result.stderr)
        self.assertIn(
            f"- Herdr space {space_id}: herdr-app do space.rename failed: the space is busy",
            result.stderr,
        )
        self.assertIn(f"rename it with: {command}", result.stderr)
        self.assertIn("nice", self.workspace_names())
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", new_label]
        )

    def test_rename_without_a_worktree_picks_one_with_fzf(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "nice", FAKE_FZF_PICK=self.label)

        self.assertIn(f"Renamed {self.label} to {self.repo_name}/nice", result.stdout)

    def test_rename_help_says_the_folder_keeps_its_path(self) -> None:
        help_text = " ".join(self.run_ok("rename", "--help").stdout.split())

        self.assertIn(
            "Rename a worktree and every Rex session and Herdr space it is open in; its folder keeps its path and its name.",
            help_text,
        )
        self.assertIn("OLD NAME in the current repository, or REPO/NAME", help_text)
        self.assertIn("NEW its new name, one path component", help_text)
