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
        result = self.run_ok("open", cwd=inside_a2, FAKE_FZF_PICK="")

        self.assertEqual(result.stdout.strip(), str(inside_a2.parent))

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

    def test_commands_without_a_worktree_or_fzf_show_their_help(self) -> None:
        self.new_worktree()

        for command in ("open", "reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_cli(
                    command, WORKTREES_FZF_PATH=str(self.root / "missing-fzf")
                )
                self.assertEqual(result.returncode, 2)
                self.assertIn("give a WORKTREE instead", result.stderr)
                self.assertIn(f"usage: worktrees {command}", result.stderr)
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())

    def test_implicit_commands_use_current_workspace_but_open_still_picks(self) -> None:
        self.new_worktree()
        self.new_worktree("a2")
        inside = self.worktree / "sub"
        inside.mkdir()
        _ = self.run_ok("open", cwd=inside, FAKE_FZF_PICK="repo/a2")
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new2"})
        for command in ("reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_cli(
                    command, "--dry-run", cwd=inside, FAKE_FZF_PICK="repo/a2"
                )
                self.assertIn(self.label, result.stdout + result.stderr)
                self.assertNotIn("repo/a2", result.stdout + result.stderr)

        _ = self.run_ok("close", "a2", cwd=inside)
        self.assertEqual(self.sessions()[-1]["label"], self.label)
        _ = self.run_ok("rename", "renamed", cwd=inside)
        self.assertEqual(self.sessions()[-1]["label"], "repo/renamed")
