"""Picking a worktree in fzf when a command is given none."""

from __future__ import annotations

from typing import final

from .support import WorktreesTestCase


@final
class PickerTests(WorktreesTestCase):
    def test_reset_close_and_remove_without_a_worktree_pick_one_with_fzf(self) -> None:
        self.new_worktree()

        _ = self.run_ok("reset", "--dry-run", FAKE_FZF_PICK=self.label)
        closed = self.run_ok("close", FAKE_FZF_PICK=self.label)
        removed = self.run_ok("remove", FAKE_FZF_PICK=self.label)

        self.assertIn(f"Close Rex session {self.label}", closed.stdout)
        self.assertIn(f"Remove {self.label}", removed.stdout)
        self.assertFalse(self.worktree.exists())

    def test_picker_lists_the_worktree_it_runs_in_first(self) -> None:
        self.new_worktree()
        self.new_worktree("a2")
        inside_a2 = self.worktree.parent / "a2" / "sub"
        inside_a2.mkdir()

        # An empty pick takes fzf's first line, where its cursor starts.
        result = self.run_ok("close", "--dry-run", cwd=inside_a2, FAKE_FZF_PICK="")

        self.assertIn(f"Close Rex session {self.repo_name}/a2", result.stdout)
        self.assertNotIn(self.label, result.stdout)

    def test_reset_close_and_remove_picker_closed_without_a_pick_does_nothing(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        for command in ("reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_ok(command, FAKE_FZF_PICK="no such worktree")
                self.assertEqual((result.stdout, result.stderr), ("", ""))
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue((self.worktree / "edited").exists())

    def test_commands_without_a_worktree_or_fzf_point_to_their_help(self) -> None:
        self.new_worktree()

        for command in ("open", "reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_cli(
                    command, WORKTREES_FZF_PATH=str(self.root / "missing-fzf")
                )
                self.assertEqual(result.returncode, 2)
                self.assertIn("; give a WORKTREE instead\n", result.stderr)
                self.assertTrue(
                    result.stderr.endswith(
                        f"Run 'worktrees {command} --help' for usage.\n"
                    ),
                    result.stderr,
                )
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())
