"""remove: deleting a worktree once it is safe to."""

from __future__ import annotations

import os
import shlex
import subprocess
from typing import final

from .support import CLI, LOCAL_APP, WorktreesTestCase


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

    def test_close_and_remove_from_its_own_session(self) -> None:
        self.new_worktree()
        result = self.run_ok(
            "remove",
            "-c",
            cwd=self.worktree,
            stdin="yes\n",
            REX_BLOCK="session:new1/2",
            REX_STUB_REQUIRE_DETACHED=str(os.getsid(0)),
            REX_STUB_CWD=str(self.repo),
        )
        self.assertIn(f"Close Rex session {self.label}", result.stdout)
        self.assertIn(str(self.worktree), result.stdout)
        self.assertIn("Proceed?", result.stderr)
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:mine"})
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertFalse(self.worktree.exists())

    def test_close_dry_run_decline_and_eof_keep_everything(self) -> None:
        self.new_worktree()
        before = self.sessions()
        plan = self.run_ok("remove", "a1", "--close", "--dry-run")
        self.assertIn("Close Rex session", plan.stdout)
        self.assertIn("Remove repo/a1", plan.stdout)
        self.assertNotIn("Proceed?", plan.stderr)
        for reply in ("no\n", "", "\n"):
            result = self.run_cli("remove", "a1", "-c", stdin=reply)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("cancelled", result.stderr)
        self.assertEqual(self.sessions(), before)
        self.assertTrue(self.worktree.exists())

    def test_implicit_plain_removal_inside_requires_confirmation(self) -> None:
        _ = self.run_ok("new", "a1")
        result = self.run_cli("remove", cwd=self.worktree)
        self.assertIn("cancelled", result.stderr)
        self.assertTrue(self.worktree.exists())

    def test_close_refuses_before_ending_sessions_if_work_is_unsafe(self) -> None:
        self.new_worktree()
        before = self.sessions()
        _ = (self.worktree / "edited").write_text("change\n")
        result = self.run_cli("remove", "--close", "a1", stdin="y\n")
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn(
            f"then run again: worktrees remove {self.label} --close", result.stderr
        )
        self.assertNotIn("Proceed?", result.stderr)
        self.assertEqual(self.sessions(), before)
        self.assertTrue(self.worktree.exists())

    def test_close_rechecks_for_late_edits(self) -> None:
        self.new_worktree()
        edited = self.worktree / "edited"
        result = self.run_cli(
            "remove", "a1", "-c", stdin="y\n", REX_STUB_ON_CLOSE_EDIT=str(edited)
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertEqual(edited.read_text(), "late edit")
        self.assertEqual(len(self.sessions()), 1)

    def test_close_never_kills_surviving_processes_or_deletes_their_checkout(
        self,
    ) -> None:
        self.new_worktree()
        result = self.run_cli(
            "remove",
            "a1",
            "-c",
            stdin="y\n",
            FAKE_LSOF_OUTPUT=f"p777\nR1\ncnode\nn{self.worktree}\n",
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("777  node", result.stderr)
        self.assertTrue(self.worktree.exists())

    def test_unknown_caller_also_closes_independently(self) -> None:
        self.new_worktree()
        result = self.run_ok(
            "remove",
            "-c",
            cwd=self.worktree,
            stdin="y\n",
            REX_BLOCK="",
            REX_STUB_REQUIRE_DETACHED=str(os.getsid(0)),
        )
        self.assertIn("cd elsewhere", result.stderr)
        self.assertFalse(self.worktree.exists())
        self.assertEqual(self.performed(), [])

    def test_rename_while_confirming_cancels_removal(self) -> None:
        _ = self.run_ok("new", "a1")
        with subprocess.Popen(
            [CLI, "remove", "-c", "a1"],
            cwd=self.repo,
            env=self.env,
            text=True,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        ) as pending:
            assert pending.stdout is not None
            self.assertIn(f"Remove {self.label}", pending.stdout.readline())
            _ = self.run_ok("rename", "a1", "renamed")
            _ = self.run_ok("open", "renamed")
            _, error = pending.communicate("y\n", timeout=30)
            self.assertEqual(pending.returncode, 1)
            self.assertIn(f"{self.label} changed", error)
        self.assertTrue(self.worktree.is_dir())
        self.assertIn("renamed", self.workspace_names())
        self.assertEqual(self.sessions()[-1]["label"], "repo/renamed")

    def test_combined_removal_keeps_the_full_jj_workspace_name(self) -> None:
        _ = self.run_ok("repo", "add")
        side = self.root / "side"
        _ = self.jj(self.repo, "workspace", "add", "--name", "feature/test", str(side))
        label = "repo/feature/test"
        _ = self.run_ok("open", label)
        plan = self.run_ok("remove", label, "--close", "--dry-run")
        self.assertIn(f"Remove {label}", plan.stdout)
        self.assertTrue(side.is_dir())
        _ = self.run_ok("remove", "-c", cwd=side, stdin="y\n")
        self.assertFalse(side.exists())
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertEqual(len(self.sessions()), 1)
