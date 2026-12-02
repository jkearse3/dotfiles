"""list: every worktree with its state and where it is open."""

from __future__ import annotations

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

    def test_list_refuses_json_with_names(self) -> None:
        for given in (("--names", "--json"), ("--json", "--names")):
            with self.subTest(given=given):
                result = self.run_cli("list", *given)

                self.assertEqual(result.returncode, 2)
                self.assertEqual(
                    result.stderr,
                    "worktrees: --json and --names cannot be used together\n"
                    + "Run 'worktrees list --help' for usage.\n",
                )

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
