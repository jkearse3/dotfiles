"""new: creating a worktree."""

from __future__ import annotations

import shlex
import shutil
import subprocess
from typing import final

from .support import LOCAL_APP, WorktreesTestCase


@final
class NewTests(WorktreesTestCase):
    def test_new_creates_only_the_worktree_on_trunk_without_asking_rex(self) -> None:
        result = self.run_ok("new", "a1", REX_STUB_DOWN="1")

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertEqual(
            self.commit(self.worktree, "@-"), self.commit(self.repo, "trunk()")
        )
        self.assertEqual(self.rex_calls(), [])

    def test_new_refuses_an_existing_worktree_naming_open(self) -> None:
        self.new_worktree()

        result = self.run_cli("new", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"{self.label} already exists; open it with: worktrees open {self.label}",
            result.stderr,
        )
        self.assertNotIn("Workspace named", result.stderr)

    def test_new_over_a_worktree_whose_folder_is_gone_says_how_to_forget_it(
        self,
    ) -> None:
        _ = self.run_ok("new", "a1")
        shutil.rmtree(self.worktree)

        result = self.run_cli("new", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertNotIn("already exists", result.stderr)
        self.assertIn(
            f"jj still records workspace a1, but its folder, ~/.worktrees/{self.repo_folder}/a1, no longer holds it",
            result.stderr,
        )
        forget = result.stderr.split("to create it again, first run: ", 1)[
            1
        ].removesuffix("\n")
        self.assertEqual(
            forget,
            f"jj -R {self.repo} workspace forget a1 && git -C {self.repo} worktree prune",
        )
        _ = subprocess.run(
            ["bash", "-c", forget],
            cwd=self.root,
            env=self.env,
            check=True,
            capture_output=True,
        )
        _ = self.run_ok("new", "a1")
        self.assertTrue(self.worktree.is_dir())

    def test_new_over_a_renamed_worktrees_folder_names_the_worktree_holding_it(
        self,
    ) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("rename", "a1", "nice")

        result = self.run_cli("new", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"{self.worktree} holds workspace nice; choose another name", result.stderr
        )
        self.assertEqual(sorted(self.workspace_names()), ["default", "nice"])

    def test_new_takes_no_app(self) -> None:
        result = self.run_cli("new", "a1", "--app", "rex")

        self.assertEqual(result.returncode, 2)
        self.assertIn("unrecognized arguments: --app", result.stderr)
        self.assertFalse(self.worktree.exists())

    def test_new_starts_on_the_base_given(self) -> None:
        _ = self.jj(self.repo, "describe", "-m", "work")
        _ = self.jj(self.repo, "bookmark", "create", "work", "-r", "@")

        _ = self.run_ok("new", "a1", "--base", "work")

        self.assertEqual(
            self.commit(self.worktree, "@-"), self.commit(self.repo, "work")
        )

    def test_new_from_a_worktree_resolves_the_base_in_that_worktree(self) -> None:
        self.new_worktree()
        _ = self.jj(self.worktree, "describe", "-m", "worktree work")

        _ = self.run_ok("new", "a2", "--base", "@", cwd=self.worktree)

        self.assertEqual(
            self.commit(self.worktree.parent / "a2", "@-"),
            self.commit(self.worktree, "@"),
        )

    def test_new_rejects_a_name_with_a_slash(self) -> None:
        result = self.run_cli("new", "a/b")

        self.assertEqual(result.returncode, 1)
        self.assertIn("one path component", result.stderr)
        self.assertEqual(self.rex_calls(), [])

    def test_new_outside_a_repository_asks_to_run_it_inside_one(self) -> None:
        result = self.run_cli("new", "a1", cwd=self.root)

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "run worktrees new inside the repository the worktree belongs to",
            result.stderr,
        )
        self.assertNotIn("REPO/NAME", result.stderr)
        self.assertEqual(self.rex_calls(), [])

    def test_open_after_creation_prints_one_path_and_selects_the_session(self) -> None:
        result = self.run_ok("new", "a1", "-o", "--base", "@")
        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertEqual(self.performed()[0]["args"], {"session_id": "session:new1"})
        self.assertEqual(self.sessions()[-1]["label"], self.label)

    def test_open_failure_leaves_a_staged_worktree(self) -> None:
        result = self.run_cli("new", "a1", "--open", REX_STUB_DOWN="1")
        self.assertEqual(result.returncode, 1)
        self.assertIn(f"worktrees open {self.label}", result.stderr)
        self.assertTrue(self.worktree.is_dir())

    def test_new_in_background_creates_the_session_without_showing_it(self) -> None:
        result = self.run_ok("new", "a1", "-b")

        self.assertEqual(result.stdout, f"{self.worktree}\n")
        self.assertEqual(self.sessions()[-1]["label"], self.label)
        self.assertEqual(self.performed(), [])

    def test_new_refuses_to_both_show_and_background(self) -> None:
        result = self.run_cli("new", "a1", "-o", "-b")

        self.assertEqual(result.returncode, 2)
        self.assertIn("not allowed with argument", result.stderr)
        self.assertFalse(self.worktree.exists())
        self.assertFalse(self.registry().exists())
        self.assertEqual(self.rex_calls(), [])

    def test_failed_background_open_retries_in_background(self) -> None:
        result = self.run_cli("new", "a1", "-b", REX_STUB_DOWN="1", REX_BLOCK="")

        self.assertEqual(result.returncode, 1)
        retry = shlex.split(result.stderr.split("retry with: ")[1])
        self.assertEqual(
            retry,
            ["worktrees", "open", self.label, "--app", "rex", "--background"],
        )
        _ = self.run_ok(*retry[1:], REX_BLOCK="")
        self.assertEqual(self.sessions()[-1]["label"], self.label)
        self.assertEqual(self.performed(), [])

    def test_new_open_uses_the_calling_panes_owner(self) -> None:
        newer = {
            **LOCAL_APP,
            "client_id": "client:other",
            "connected_at": "2026-04-01T00:00:00Z",
        }
        self.set_rex(sessions=[], clients=[LOCAL_APP, newer])
        _ = self.run_ok("new", "a1", "-o")
        self.assertEqual(self.performed()[0]["client_id"], "client:local")
        result = self.run_cli("open", "a1", REX_STUB_OWNER="")
        self.assertIn("cannot identify", result.stderr)
        self.assertEqual(self.performed(), [])

    def test_open_retry_works_outside_rex_for_quoted_names(self) -> None:
        _ = self.run_ok("repo", "add", "--name", "some repo")
        result = self.run_cli("new", "a1", "-o", REX_STUB_DOWN="1", REX_BLOCK="")
        self.assertIn("retry with: ", result.stderr)
        retry = shlex.split(result.stderr.split("retry with: ")[1])
        self.assertEqual(retry, ["worktrees", "open", "some repo/a1", "--app", "rex"])
        _ = self.run_ok(*retry[1:], REX_BLOCK="")
        self.assertEqual(self.sessions()[-1]["label"], "some repo/a1")
