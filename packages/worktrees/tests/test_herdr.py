"""Herdr app spaces: how open, list, close, and remove act on them."""

from __future__ import annotations

from typing import final

from .support import UNRELATED_SESSION, UNRELATED_SPACE, WorktreesTestCase, herdr_space


@final
class HerdrTests(WorktreesTestCase):
    def test_open_in_herdr_creates_a_space_named_after_the_worktree_then_shows_it(
        self,
    ) -> None:
        _ = self.run_ok("new", "a1")

        created = self.run_ok("open", "a1", "--app", "herdr")
        created_actions = self.herdr_actions()
        shown = self.run_ok("open", "a1", "--app", "herdr")

        self.assertEqual(created.stdout, f"{self.worktree}\n")
        self.assertIn(f"Created Herdr space {self.label}", created.stderr)
        self.assertEqual(
            created_actions,
            [
                ("space.new", {"name": self.label, "folder": str(self.worktree)}),
                ("space.select", {"id": "spcnew1"}),
            ],
        )
        self.assertNotIn("Created", shown.stderr)
        self.assertEqual(self.herdr_actions(), [("space.select", {"id": "spcnew1"})])
        self.assertEqual(
            [space["name"] for space in self.herdr_spaces()], ["dotfiles", self.label]
        )
        self.assertEqual(self.rex_calls(), [])

    def test_open_in_rex_and_herdr_shows_both(self) -> None:
        _ = self.run_ok("new", "a1")

        _ = self.run_ok("open", "a1", "--app", "rex", "--app", "herdr")

        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new1"})
        self.assertEqual(
            [action for action, _ in self.herdr_actions()],
            ["space.new", "space.select"],
        )

    def test_only_local_spaces_named_with_the_label_belong_to_a_worktree(self) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        self.set_herdr(
            spaces=[
                *self.herdr_spaces(),
                # Opened by hand in the worktree's folder, renamed, or on
                # another machine.
                herdr_space("spcbyhand", "a1", str(self.worktree)),
                herdr_space("spcrenamed", "login work", str(self.worktree)),
                herdr_space("spcremote", self.label, str(self.worktree), machine="vps"),
            ]
        )

        rows = self.ls_json()
        lines = self.run_ok("list").stdout.splitlines()

        self.assertEqual(
            rows[0]["open"],
            [{"app": "rex", "id": "session:new1"}, {"app": "herdr", "id": space_id}],
        )
        self.assertEqual(lines[1].split(), [self.label, "free", "Rex,", "Herdr"])

    def test_list_counts_every_space_of_a_worktree(self) -> None:
        space_id = self.new_herdr_worktree()
        self.set_herdr(
            spaces=[
                *self.herdr_spaces(),
                herdr_space("spcdup", self.label, "/elsewhere"),
            ]
        )

        lines = self.run_ok("list").stdout.splitlines()

        self.assertEqual(lines[1].split(), [self.label, "free", "Herdr", "(2)"])
        self.assertEqual(
            self.ls_json()[0]["open"],
            [{"app": "herdr", "id": space_id}, {"app": "herdr", "id": "spcdup"}],
        )

    def test_open_in_a_herdr_terminal_acts_in_herdr(self) -> None:
        _ = self.run_ok("new", "a1")
        self.set_herdr(spaces=[UNRELATED_SPACE], terminals={"t1": "spcmine"})

        result = self.run_ok("open", "a1", REX_BLOCK="", HC_TERMINAL_ID="t1")

        self.assertIn(f"Created Herdr space {self.label}", result.stderr)
        self.assertEqual(self.rex_calls(), [])

    def test_a_terminal_hc_cannot_place_in_a_space_is_not_in_herdr(self) -> None:
        _ = self.run_ok("new", "a1")
        self.set_herdr(spaces=[UNRELATED_SPACE], terminals={"tcore": None})

        for terminal in ("tcore", "tgone"):
            with self.subTest(terminal=terminal):
                in_rex = self.run_ok("open", "a1", HC_TERMINAL_ID=terminal)
                outside = self.run_cli(
                    "open", "a1", REX_BLOCK="", HC_TERMINAL_ID=terminal
                )

                self.assertEqual(in_rex.stdout, f"{self.worktree}\n")
                self.assertIn("not running in Rex or Herdr", outside.stderr)
                self.assertEqual(self.herdr_actions(), [])

    def test_open_in_both_apps_terminals_asks_for_one(self) -> None:
        _ = self.run_ok("new", "a1")
        self.set_herdr(spaces=[UNRELATED_SPACE], terminals={"t1": "spcmine"})

        result = self.run_cli("open", "a1", HC_TERMINAL_ID="t1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "running in both Rex and Herdr; choose one with --app (rex, herdr)",
            result.stderr,
        )

    def test_without_a_herdr_window_herdr_has_no_spaces(self) -> None:
        self.new_worktree()

        listed = self.run_ok("list", HERDR_STUB_NO_WINDOW="1")
        closed = self.run_ok("close", "a1", "--dry-run", HERDR_STUB_NO_WINDOW="1")
        refused = self.run_cli("remove", "a1", HERDR_STUB_NO_WINDOW="1")
        _ = self.run_ok("close", "a1", HERDR_STUB_NO_WINDOW="1")
        removed = self.run_ok("remove", "a1", HERDR_STUB_NO_WINDOW="1")

        self.assertEqual(
            listed.stdout.splitlines()[1].split(), [self.label, "free", "Rex"]
        )
        self.assertEqual(listed.stderr, "")
        self.assertIn(f"Close Rex session {self.label}", closed.stdout)
        self.assertIn("it is open in 1 Rex session;", refused.stderr)
        self.assertNotIn("Herdr", refused.stderr)
        self.assertIn(f"Remove {self.label}", removed.stdout)
        self.assertFalse(self.worktree.exists())

    def test_open_in_herdr_without_a_window_fails_and_creates_nothing(self) -> None:
        _ = self.run_ok("new", "a1")

        result = self.run_cli("open", "a1", "--app", "herdr", HERDR_STUB_NO_WINDOW="1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "no Herdr window is open; open the Herdr app and run again", result.stderr
        )
        self.assertNotIn("Created", result.stderr)

    def test_a_failing_herdr_window_fails_close_and_remove_but_not_list(self) -> None:
        self.new_worktree()

        listed = self.run_ok("list", HERDR_STUB_BROKEN="1")
        closed = self.run_cli("close", "a1", HERDR_STUB_BROKEN="1")
        removed = self.run_cli("remove", "a1", HERDR_STUB_BROKEN="1")

        self.assertIn(
            "warning: Herdr spaces unknown: herdr-app ls failed: the window did not answer",
            listed.stderr,
        )
        self.assertEqual(
            listed.stdout.splitlines()[1].split(), [self.label, "free", "Rex"]
        )
        for result in (closed, removed):
            self.assertEqual(result.returncode, 1)
            self.assertIn(
                "herdr-app ls failed: the window did not answer", result.stderr
            )
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())

    def test_close_closes_the_worktrees_spaces_and_sessions(self) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        self.set_herdr(
            spaces=[
                *self.herdr_spaces(),
                herdr_space("spcdup", self.label, str(self.worktree)),
            ]
        )

        result = self.run_ok("close", "a1")

        self.assertIn(
            f"Close Herdr space {self.label}: 1 tab (1), 1 terminal", result.stdout
        )
        self.assertIn(
            f"Close Herdr space {self.label}: 2 tabs (1, fix login), 3 terminals",
            result.stdout,
        )
        self.assertIn(f"Close Rex session {self.label}", result.stdout)
        self.assertEqual(
            self.herdr_actions(),
            [
                ("space.close", {"id": space_id, "confirmed": True}),
                ("space.close", {"id": "spcdup", "confirmed": True}),
            ],
        )
        self.assertEqual(self.herdr_spaces(), [UNRELATED_SPACE])
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])

    def test_close_with_app_herdr_leaves_rex_sessions_and_dry_run_closes_nothing(
        self,
    ) -> None:
        _ = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")

        dry = self.run_ok("close", "a1", "--app", "herdr", "--dry-run")
        dry_actions = self.herdr_actions()
        result = self.run_ok("close", "a1", "--app", "herdr")

        self.assertIn("Dry run; nothing changed.", dry.stdout)
        self.assertEqual(dry_actions, [])
        self.assertNotIn("Rex", result.stdout)
        self.assertEqual(self.herdr_spaces(), [UNRELATED_SPACE])
        self.assertEqual(len(self.sessions()), 2)

    def test_close_closes_the_space_it_runs_in_last(self) -> None:
        space_id = self.new_herdr_worktree()
        self.set_herdr(
            spaces=[
                *self.herdr_spaces(),
                herdr_space("spcdup", self.label, str(self.worktree)),
            ],
            terminals={"tcaller": space_id},
        )

        _ = self.run_ok("close", "a1", REX_BLOCK="", HC_TERMINAL_ID="tcaller")

        self.assertEqual(
            [arguments["id"] for _, arguments in self.herdr_actions()],
            ["spcdup", space_id],
        )

    def test_remove_refuses_an_open_space_naming_close(self) -> None:
        _ = self.new_herdr_worktree()

        only_herdr = self.run_cli("remove", "a1")
        _ = self.run_ok("open", "a1", "--app", "rex")
        both = self.run_cli("remove", "a1")

        self.assertEqual(only_herdr.returncode, 1)
        self.assertIn(
            f"it is open in 1 Herdr space; close it with: worktrees close {self.label}",
            only_herdr.stderr,
        )
        self.assertIn(
            f"it is open in 1 Rex session and 1 Herdr space; close them with: worktrees close {self.label}",
            both.stderr,
        )
        self.assertTrue(self.worktree.exists())
