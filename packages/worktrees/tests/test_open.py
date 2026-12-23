"""open: showing a worktree in Rex."""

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
            "not running in Rex; choose an app with --app (rex)",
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
        self.assertIn("invalid choice", result.stderr)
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

    def test_open_in_background_creates_the_session_without_showing_it(self) -> None:
        self.new_worktree()
        for clients in ([LOCAL_APP], [REMOTE_APP, CLI_CLIENT]):
            with self.subTest(clients=clients):
                self.set_rex(sessions=[UNRELATED_SESSION], clients=clients)

                result = self.run_ok("open", "a1", "-b")

                self.assertEqual(result.stdout, f"{self.worktree}\n")
                self.assertIn(f"Created Rex session {self.label}", result.stderr)
                self.assertNotIn("No Rex app", result.stderr)
                self.assertEqual(self.sessions()[-1]["label"], self.label)
                self.assertEqual(self.performed(), [])

    def test_open_in_background_leaves_an_open_worktree_alone(self) -> None:
        self.new_worktree()
        before = self.sessions()

        result = self.run_ok("open", "a1", "--background")

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertIn(f"{self.label} is already open in Rex", result.stderr)
        self.assertEqual(self.sessions(), before)
        self.assertEqual(self.performed(), [])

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

    def test_new_sessions_go_below_main_and_reopening_preserves_order(self) -> None:
        main = {"session_id": "session:main", "label": "shell", "cwd": str(self.repo)}
        other = {"session_id": "session:other", "label": "shell"}
        self.set_rex(sessions=[other, main, UNRELATED_SESSION], clients=[LOCAL_APP])

        _ = self.run_ok("new", "a1", "-o")
        _ = self.run_ok("new", "a2")
        _ = self.run_ok("open", "a2")
        expected = [
            "session:other",
            "session:main",
            "session:new4",
            "session:new3",
            "session:mine",
        ]
        self.assertEqual([s["session_id"] for s in self.sessions()], expected)

        _ = self.run_ok("open", "a1")
        self.assertEqual([s["session_id"] for s in self.sessions()], expected)
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new3"})

    def test_no_unique_main_keeps_rex_order(self) -> None:
        _ = self.run_ok("new", "a1", "-o")
        self.assertFalse(
            any(call[:2] == ["session", "move"] for call in self.rex_calls())
        )
        _ = self.run_ok("new", "a2", "-o", REX_STUB_CWD=str(self.repo))
        self.assertFalse(
            any(call[:2] == ["session", "move"] for call in self.rex_calls())
        )
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new2"})

    def test_placement_failure_still_shows_the_new_session(self) -> None:
        for name, lookup, move in (("lookup", "1", ""), ("move", "", "1")):
            with self.subTest(lookup=lookup, move=move):
                self.set_rex(sessions=[UNRELATED_SESSION], clients=[LOCAL_APP])
                result = self.run_ok(
                    "new",
                    name,
                    "-o",
                    REX_STUB_CWD=str(self.repo),
                    REX_STUB_PROCESS_FAIL=lookup,
                    REX_STUB_MOVE_FAIL=move,
                )
                self.assertIn("Could not place", result.stderr)
                self.assertEqual(
                    self.performed()[0]["args"], {"session_id": "session:new1"}
                )
