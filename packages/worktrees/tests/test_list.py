"""list: every worktree with its state and where it is open."""

from __future__ import annotations

import json
from pathlib import Path
from typing import cast, final

from .support import LOCAL_APP, WorktreesTestCase


@final
class ListTests(WorktreesTestCase):
    def test_list_reports_free_and_busy_worktrees_and_leaves_other_sessions_out(
        self,
    ) -> None:
        self.new_worktree()
        self.new_worktree("a2")
        _ = (self.worktree.parent / "a2" / "edited").write_text("change\n")
        _ = self.jj(self.worktree.parent / "a2", "describe", "-m", "fix the login")

        rows = self.ls_json()

        self.assertEqual(
            [(row["label"], row["state"], row["task"], row["open"]) for row in rows],
            [
                (self.label, "free", "", [{"app": "rex", "id": "session:new1"}]),
                (
                    f"{self.repo_name}/a2",
                    "busy",
                    "fix the login",
                    [{"app": "rex", "id": "session:new2"}],
                ),
            ],
        )

    def test_list_names_a_worktrees_bookmark_as_its_task(self) -> None:
        self.new_worktree()
        _ = self.jj(self.worktree, "describe", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@")

        self.assertEqual(self.ls_json()[0]["task"], "login-fix")

    def test_list_names_lists_worktree_arguments_without_reading_state_or_rex(
        self,
    ) -> None:
        self.new_worktree()

        inside = self.run_ok("list", "--names").stdout.splitlines()
        outside = self.run_ok("list", "--names", cwd=self.root).stdout.splitlines()

        self.assertEqual(inside, ["a1", self.label])
        self.assertEqual(outside, [self.label])
        self.assertEqual(self.rex_calls(), [])

    def test_list_table_lists_worktrees(self) -> None:
        self.new_worktree()

        lines = self.run_ok("list").stdout.splitlines()

        self.assertEqual(lines[0].split(), ["WORKTREE", "STATE", "OPEN", "TASK"])
        self.assertEqual(lines[1].split(), [self.label, "free", "Rex"])

    def test_list_counts_every_session_of_a_worktree(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])
        _ = self.run_ok("new", "never-opened")

        lines = self.run_ok("list").stdout.splitlines()
        rows = self.ls_json()

        self.assertEqual(lines[1].split(), [self.label, "free", "Rex", "(2)"])
        self.assertEqual(lines[2].split()[2], "-")
        self.assertEqual(len(cast(list[object], rows[0]["open"])), 2)
        self.assertEqual(rows[1]["open"], [])

    def test_current_scope_and_independent_activity_signals(self) -> None:
        self.new_worktree()
        other = self.init_repository(self.root / "other")
        unrelated = Path(self.run_ok("new", "other-task", cwd=other).stdout.strip())

        def recorded_commit() -> str:
            return self.jj(
                unrelated,
                "--ignore-working-copy",
                "log",
                "--no-graph",
                "-r",
                "@",
                "-T",
                "commit_id",
            )

        before = recorded_commit()
        _ = (unrelated / "pending").write_text("leave this edit unsnapshotted")
        for cwd in (self.repo, self.worktree):
            result = self.run_ok(
                "list",
                "--json",
                "--current",
                cwd=cwd,
                FAKE_LSOF_OUTPUT=f"p42\nR1\ncnode\nn{self.worktree}/sub\n",
            )
            rows = json.loads(result.stdout)
            self.assertEqual([row["label"] for row in rows], [self.label])
            self.assertEqual(rows[0]["state"], "free")
            self.assertEqual(rows[0]["unsaved"], [])
            self.assertEqual(rows[0]["open"][0]["id"], "session:new1")
            self.assertEqual(rows[0]["processes"][0]["pid"], 42)
            self.assertEqual(recorded_commit(), before)
        self.assertEqual(len(self.ls_json()), 2)
        self.assertNotEqual(recorded_commit(), before)
        _ = self.run_ok("list", "--current", "--names", FAKE_LSOF_FAIL="1")
        self.assertEqual(self.rex_calls(), [])

    def test_failed_observations_are_distinct_from_idle(self) -> None:
        _ = self.run_ok("new", "a1")
        _ = (self.worktree / "edited").write_text("change")
        result = self.run_ok(
            "list", "--current", "--json", REX_STUB_DOWN="1", FAKE_LSOF_FAIL="1"
        )
        row = json.loads(result.stdout)[0]
        self.assertIn("rex", row["open_errors"])
        self.assertIsNone(row["processes"])
        self.assertIn("lsof", row["process_error"])
        self.assertEqual(len(row["unsaved"]), 1)

    def test_unregistered_current_repository_is_not_an_empty_inventory(self) -> None:
        result = self.run_cli("list", "--current", "--json")
        self.assertEqual(result.returncode, 1)
        self.assertEqual(json.loads(result.stdout)["error"], "inventory_failed")
