"""close: closing every surface a worktree is open in."""

from __future__ import annotations

from typing import final

from .support import LOCAL_APP, UNRELATED_SESSION, WorktreesTestCase


@final
class CloseTests(WorktreesTestCase):
    def test_close_closes_only_the_worktrees_session_and_keeps_its_work(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_ok("close", "a1")

        self.assertIn(
            f"Close Rex session {self.label}: 1 tab (Window 1), 2 panes", result.stdout
        )
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])
        self.assertTrue((self.worktree / "edited").exists())

    def test_close_dry_run_changes_nothing(self) -> None:
        self.new_worktree()

        result = self.run_ok("close", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertEqual(len(self.sessions()), 2)

    def test_close_without_a_session_reports_it_and_succeeds(self) -> None:
        self.new_worktree()
        self.set_rex(sessions=[UNRELATED_SESSION], clients=[LOCAL_APP])

        result = self.run_ok("close", "a1")

        self.assertIn("nothing to close", result.stderr)
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])

    def test_close_closes_every_session_of_the_worktree(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        result = self.run_ok("close", "a1")

        self.assertEqual(result.stdout.count(f"Close Rex session {self.label}"), 2)
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])

    def test_close_closes_the_session_it_runs_in_last(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        _ = self.run_ok("close", "a1", REX_BLOCK="session:new1/2")

        kills = [call[1] for call in self.rex_calls() if call[0] == "kill"]
        self.assertEqual(kills, ["session:dup", "session:new1"])
