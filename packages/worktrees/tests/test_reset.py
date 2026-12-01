"""reset: moving a worktree onto a new change on trunk()."""

from __future__ import annotations

from typing import final

from .support import WorktreesTestCase


@final
class ResetTests(WorktreesTestCase):
    def test_reset_refuses_uncommitted_edits_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn("(no description)", result.stderr)
        self.assertIn(f"then run again: worktrees reset {self.label}", result.stderr)
        self.assertTrue((self.worktree / "edited").exists())

    def test_reset_refuses_a_described_empty_change(self) -> None:
        self.new_worktree()
        _ = self.jj(self.worktree, "describe", "-m", "plan the fix")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("plan the fix (empty)", result.stderr)

    def test_reset_refuses_committed_work_without_a_bookmark(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        committed = self.commit(self.worktree, "@-")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn("fix the login", result.stderr)
        self.assertEqual(self.commit(self.worktree, "@-"), committed)
        self.assertEqual(self.ls_json()[0]["state"], "busy")

    def test_reset_moves_bookmarked_work_off_the_worktree_and_keeps_the_session(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@-")
        kept = self.commit(self.worktree, "login-fix")

        _ = self.run_ok("reset", "a1")

        self.assertEqual(
            self.commit(self.worktree, "@-"), self.commit(self.repo, "trunk()")
        )
        self.assertEqual(self.commit(self.repo, "login-fix"), kept)
        self.assertFalse((self.worktree / "edited").exists())
        self.assertEqual(self.ls_json()[0]["state"], "free")
        self.assertEqual(len(self.sessions()), 2)
        self.assertNotIn("kill", [call[0] for call in self.rex_calls()])

    def test_reset_dry_run_changes_nothing(self) -> None:
        self.new_worktree()
        working_copy = self.commit(self.worktree, "@")

        result = self.run_ok("reset", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertEqual(self.commit(self.worktree, "@"), working_copy)
