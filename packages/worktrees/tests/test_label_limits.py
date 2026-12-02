"""Refusing names whose labels a terminal app would not accept."""

from __future__ import annotations

from typing import final

from .support import (
    CLI_CLIENT,
    LOCAL_APP,
    REMOTE_APP,
    UNRELATED_SESSION,
    UNRELATED_SPACE,
    WorktreesTestCase,
    herdr_space,
)


@final
class LabelLimitTests(WorktreesTestCase):
    def name_for_label_bytes(self, label_bytes: int, *, fill: str = "n") -> str:
        """Return a worktree NAME whose label in this repository is LABEL_BYTES long.

        NAME is FILL characters padded with n, and the length counts UTF-8
        bytes.
        """
        room = label_bytes - len(f"{self.repo_name}/".encode())
        fill_bytes = len(fill.encode())
        self.assertGreater(
            room, fill_bytes, "the test repository's path leaves no room for a name"
        )
        return fill * (room // fill_bytes) + "n" * (room % fill_bytes)

    def label_limit_refusal(self, name: str) -> str:
        """Return what new and rename say when NAME makes a label too long for Rex."""
        label = f"{self.repo_name}/{name}"
        room = 128 - len(f"{self.repo_name}/".encode())
        return f"{label} is {len(label.encode())} bytes; Rex session labels hold at most 128, so give a name of at most {room} bytes"

    def test_new_refuses_a_label_longer_than_rex_accepts_and_creates_nothing(
        self,
    ) -> None:
        too_long = self.name_for_label_bytes(129)
        # At most 128 characters, but 129 bytes.
        multibyte = self.name_for_label_bytes(129, fill="é")
        fits = self.name_for_label_bytes(128)

        refused = [(name, self.run_cli("new", name)) for name in (too_long, multibyte)]

        self.assertLessEqual(len(f"{self.repo_name}/{multibyte}"), 128)
        for name, result in refused:
            with self.subTest(name=name):
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(self.label_limit_refusal(name), result.stderr)
        self.assertFalse(self.registry().exists())
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertFalse((self.root / "home" / ".worktrees").exists())

        _ = self.run_ok("new", fits)
        _ = self.run_ok("open", fits, "--app", "rex")
        self.assertEqual(self.sessions()[-1]["label"], f"{self.repo_name}/{fits}")

    def test_rename_refuses_a_label_longer_than_rex_accepts_and_renames_nothing(
        self,
    ) -> None:
        self.new_worktree()
        sessions = self.sessions()
        too_long = self.name_for_label_bytes(129)
        fits = self.name_for_label_bytes(128)

        refused = self.run_cli("rename", "a1", too_long)

        self.assertEqual(refused.returncode, 1, refused.stdout)
        self.assertIn(self.label_limit_refusal(too_long), refused.stderr)
        self.assertEqual(sorted(self.workspace_names()), ["a1", "default"])
        self.assertEqual(self.sessions(), sessions)
        self.assertEqual(self.rex_calls(), [])

        renamed = self.run_ok("rename", "a1", fits)
        self.assertIn(
            f"Renamed {self.label} to {self.repo_name}/{fits}, with 1 Rex session",
            renamed.stdout,
        )
        self.assertEqual(
            [session["label"] for session in self.sessions()],
            ["dotfiles", f"{self.repo_name}/{fits}"],
        )

        # The limit is checked before NEW is compared with the worktree's own name.
        _ = self.add_outside_worktree(too_long)
        same = self.run_cli("rename", too_long, too_long)
        self.assertEqual(same.returncode, 1, same.stdout)
        self.assertIn(self.label_limit_refusal(too_long), same.stderr)

    def test_open_refuses_a_label_longer_than_rex_accepts_and_creates_nothing(
        self,
    ) -> None:
        _ = self.run_ok("repo", "add")
        name = self.name_for_label_bytes(129)
        folder = self.add_outside_worktree(name)
        label = f"{self.repo_name}/{name}"
        room = 128 - len(f"{self.repo_name}/".encode())

        result = self.run_cli("open", name, "--app", "herdr", "--app", "rex")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn(
            f"{label} is 129 bytes; Rex session labels hold at most 128, "
            + f"so give it a name of at most {room} bytes with: worktrees rename {label} NEW",
            result.stderr,
        )
        self.assertEqual([call for call in self.rex_calls() if call[0] == "new"], [])
        self.assertEqual(self.herdr_actions(), [])
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])
        self.assertEqual(self.herdr_spaces(), [UNRELATED_SPACE])

        # Showing surfaces that already exist needs no check.
        self.set_rex(
            sessions=[
                UNRELATED_SESSION,
                {"session_id": "session:long", "label": label},
            ],
            clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT],
        )
        self.set_herdr(
            spaces=[UNRELATED_SPACE, herdr_space("spclong", label, str(folder))]
        )
        shown = self.run_ok("open", name, "--app", "herdr", "--app", "rex")
        self.assertEqual(shown.stdout, f"{folder}\n")
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:long"})
        self.assertEqual(self.herdr_actions(), [("space.select", {"id": "spclong"})])

    def test_a_repository_name_filling_the_limit_leaves_no_room_for_a_name(
        self,
    ) -> None:
        # new registers the repository under its folder name; 127 bytes, so
        # REPO/ fills Rex's 128.
        long_name = "l" * 127
        long_repo = self.init_repository(self.root / long_name)

        def refusal(name: str) -> str:
            label = f"{long_name}/{name}"
            return (
                f"{label} is {len(label.encode())} bytes; Rex session labels hold at most 128, "
                + f"and {long_name}/ alone leaves no room for a name\n"
            )

        unregistered = self.run_cli("new", "x", cwd=long_repo)

        self.assertEqual(unregistered.returncode, 1, unregistered.stdout)
        self.assertTrue(unregistered.stderr.endswith(refusal("x")), unregistered.stderr)
        self.assertFalse(self.registry().exists())
        self.assertEqual(
            self.jj(long_repo, "workspace", "list", "-T", 'name ++ "\n"'), "default\n"
        )

        _ = self.run_ok("repo", "add", cwd=long_repo)
        registered = self.run_cli("new", "x", cwd=long_repo)
        _ = self.jj(
            long_repo, "workspace", "add", "--name", "y", str(self.root / "elsewhere-y")
        )
        unopened = self.run_cli("open", "y", "--app", "rex", cwd=long_repo)

        self.assertEqual(registered.returncode, 1, registered.stdout)
        self.assertTrue(registered.stderr.endswith(refusal("x")), registered.stderr)
        self.assertEqual(unopened.returncode, 1, unopened.stdout)
        self.assertTrue(unopened.stderr.endswith(refusal("y")), unopened.stderr)
        self.assertEqual(self.rex_calls(), [["ls", "--json"]])
