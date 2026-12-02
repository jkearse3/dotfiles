"""open: showing a worktree in Rex and Herdr."""

from __future__ import annotations

from typing import final

from .support import (
    CLI_CLIENT,
    LOCAL_APP,
    REMOTE_APP,
    UNRELATED_SESSION,
    WorktreesTestCase,
)


@final
class OpenTests(WorktreesTestCase):
    def test_open_shows_the_existing_session_without_creating_one(self) -> None:
        self.new_worktree()

        result = self.run_ok("open", "a1")

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertNotIn("new", [call[0] for call in self.rex_calls()])
        self.assertEqual(len(self.sessions()), 2)
        # The local app, not the newer one on another machine over Tailscale.
        self.assertEqual(
            self.performed(),
            [
                {
                    "client_id": "client:local",
                    "action": "session.select",
                    "args": {"session_id": "session:new1"},
                    "origin": "cli",
                }
            ],
        )

    def test_open_outside_any_app_asks_for_one(self) -> None:
        self.new_worktree()

        result = self.run_cli("open", "a1", REX_BLOCK="")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "not running in Rex or Herdr; choose an app with --app (rex, herdr)",
            result.stderr,
        )
        self.assertEqual(self.rex_calls(), [])

    def test_open_with_app_works_outside_any_app(self) -> None:
        self.new_worktree()

        result = self.run_ok("open", "a1", "--app", "rex", REX_BLOCK="")

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new1"})

    def test_open_rejects_an_unknown_app(self) -> None:
        self.new_worktree()

        result = self.run_cli("open", "a1", "--app", "nope")

        self.assertEqual(result.returncode, 2)
        self.assertEqual(
            result.stderr,
            'worktrees: invalid argument "nope" for "--app" flag: choose rex or herdr\n'
            + "Run 'worktrees open --help' for usage.\n",
        )
        self.assertEqual(self.rex_calls(), [])

    def test_open_recreates_a_closed_session(self) -> None:
        self.new_worktree()
        self.set_rex(sessions=[UNRELATED_SESSION], clients=[LOCAL_APP])

        _ = self.run_ok("open", "a1")

        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", self.label]
        )

    def test_open_by_label_works_outside_the_repository(self) -> None:
        self.new_worktree()

        result = self.run_ok("open", self.label, cwd=self.root)

        self.assertEqual(result.stdout, f"{self.worktree}\n")

    def test_open_without_a_local_app_still_creates_the_session(self) -> None:
        self.new_worktree()
        self.set_rex(sessions=[], clients=[REMOTE_APP, CLI_CLIENT])

        result = self.run_ok("open", "a1")

        self.assertIn("No Rex app on this machine", result.stderr)
        self.assertEqual(self.performed(), [])
        self.assertEqual(
            [session["label"] for session in self.sessions()], [self.label]
        )

    def test_open_rejects_an_unknown_worktree(self) -> None:
        _ = self.run_ok("repo", "add")

        result = self.run_cli("open", "missing")

        self.assertEqual(result.returncode, 1)
        self.assertIn(f"no worktree {self.repo_name}/missing", result.stderr)
        self.assertEqual(self.rex_calls(), [])

    def test_open_bare_name_outside_a_repository_asks_for_repo_name(self) -> None:
        result = self.run_cli("open", "a1", cwd=self.root)

        self.assertEqual(result.returncode, 1)
        self.assertIn("give REPO/NAME", result.stderr)
        self.assertEqual(self.rex_calls(), [])

    def test_open_shows_the_first_of_several_sessions_without_creating_one(
        self,
    ) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        _ = self.run_ok("open", "a1")

        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new1"})
        self.assertEqual(len(self.sessions()), 3)

    def test_open_without_a_worktree_picks_one_with_fzf(self) -> None:
        self.new_worktree()

        result = self.run_ok("open", FAKE_FZF_PICK=self.label)

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new1"})

    def test_open_picker_closed_without_a_pick_does_nothing(self) -> None:
        self.new_worktree()

        result = self.run_ok("open", FAKE_FZF_PICK="no such worktree")

        self.assertEqual(result.stdout, "")
        self.assertEqual(self.performed(), [])
