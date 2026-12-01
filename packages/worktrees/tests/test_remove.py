"""remove: deleting a worktree once it is safe to."""

from __future__ import annotations

import shlex
import subprocess
from typing import final

from .support import LOCAL_APP, WorktreesTestCase


@final
class RemoveTests(WorktreesTestCase):
    def close_session(self) -> None:
        _ = self.run_ok("close", "a1")

    def test_remove_deletes_a_closed_worktree_and_keeps_its_bookmarked_work(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@-")
        kept = self.commit(self.worktree, "login-fix")
        self.close_session()

        result = self.run_ok("remove", "a1")

        self.assertIn(f"Remove {self.label}: delete its folder", result.stdout)
        self.assertFalse(self.worktree.exists())
        self.assertEqual(self.commit(self.repo, "login-fix"), kept)
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertEqual(self.ls_json(), [])

    def test_remove_refuses_an_open_session_naming_close(self) -> None:
        self.new_worktree()

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(f"refusing to remove {self.label}", result.stderr)
        self.assertIn(
            f"it is open in 1 Rex session; close it with: worktrees close {self.label}",
            result.stderr,
        )
        self.assertNotIn("not under a bookmark", result.stderr)
        self.assertTrue(self.worktree.exists())

    def test_remove_counts_every_open_session(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"it is open in 2 Rex sessions; close them with: worktrees close {self.label}",
            result.stderr,
        )
        self.assertTrue(self.worktree.exists())

    def test_remove_refuses_while_programs_run_in_the_worktree(self) -> None:
        self.new_worktree()
        self.close_session()
        (self.worktree / "web").mkdir()
        running = f"p777\nR1\ncnode\nn{self.worktree}/web\np778\nR1\ncfish\nn{self.worktree}\n"

        for arguments in (["remove", "a1"], ["remove", "a1", "--dry-run"]):
            with self.subTest(arguments=arguments):
                result = self.run_cli(*arguments, FAKE_LSOF_OUTPUT=running)

                self.assertEqual(result.returncode, 1)
                self.assertIn(f"refusing to remove {self.label}", result.stderr)
                self.assertIn("2 programs are running in its folder:", result.stderr)
                self.assertIn(f"777  node  {self.worktree}/web", result.stderr)
                self.assertIn(f"778  fish  {self.worktree}", result.stderr)
                self.assertIn("stop any left with: kill 777 778", result.stderr)
                self.assertTrue(self.worktree.exists())

    def test_remove_ignores_programs_in_a_folder_that_only_shares_its_name_prefix(
        self,
    ) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok(
            "remove", "a1", FAKE_LSOF_OUTPUT=f"p777\nR1\ncnode\nn{self.worktree}0\n"
        )

        self.assertIn(f"Remove {self.label}", result.stdout)
        self.assertFalse(self.worktree.exists())

    def test_remove_ignores_the_shell_that_runs_it(self) -> None:
        self.new_worktree()
        self.close_session()
        # The command itself and the shell that started it, both inside the worktree.
        callers = f"p{{caller}}\nR4242\ncpython3\nn{self.worktree}\np4242\nR1\ncfish\nn{self.worktree}\n"

        result = self.run_ok(
            "remove", "a1", cwd=self.worktree, FAKE_LSOF_OUTPUT=callers
        )

        self.assertIn(f"Remove {self.label}", result.stdout)
        self.assertFalse(self.worktree.exists())

    def test_remove_deletes_nothing_when_programs_cannot_be_listed(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_cli("remove", "a1", FAKE_LSOF_FAIL="1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "could not list running programs with lsof: lsof: cannot list processes",
            result.stderr,
        )
        self.assertTrue(self.worktree.exists())

    def test_remove_refuses_unsaved_work_naming_the_commands_that_save_or_drop_it(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        committed = self.jj(
            self.worktree,
            "log",
            "--no-graph",
            "-r",
            "@-",
            "-T",
            "change_id.shortest(8)",
        )
        self.close_session()

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("fix the login", result.stderr)
        self.assertIn(
            f"jj -R {self.worktree} bookmark create NAME -r {committed}", result.stderr
        )
        self.assertIn(f"jj -R {self.worktree} abandon {committed}", result.stderr)
        self.assertNotIn("close it with", result.stderr)
        self.assertTrue((self.worktree / "edited").exists())

    def test_remove_advice_works_when_other_workspaces_working_copies_are_immutable(
        self,
    ) -> None:
        config = self.root / "config" / "jj" / "config.toml"
        config.parent.mkdir(parents=True)
        _ = config.write_text(
            "[revset-aliases]\n"
            + '"immutable_heads()" = "builtin_immutable_heads() | (working_copies() ~ @ ~ (builtin_immutable_heads()..@)::)"\n'
        )
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        self.close_session()

        refusal = self.run_cli("remove", "a1").stderr
        drop = next(line for line in refusal.splitlines() if "drop it:" in line).split(
            "drop it:", 1
        )[1]
        _ = subprocess.run(
            shlex.split(drop),
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
        )

        _ = self.run_ok("remove", "a1")
        self.assertFalse(self.worktree.exists())

    def test_remove_reports_every_reason_at_once(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("close it with", result.stderr)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn(f"then run again: worktrees remove {self.label}", result.stderr)

    def test_remove_dry_run_changes_nothing(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok("remove", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertTrue(self.worktree.exists())
        self.assertIn("a1", self.workspace_names())

    def test_remove_from_inside_the_worktree_says_to_leave_it(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok("remove", "a1", cwd=self.worktree)

        self.assertFalse(self.worktree.exists())
        self.assertIn("cd elsewhere", result.stderr)
