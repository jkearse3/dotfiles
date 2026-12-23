"""Drive the public JSON lifecycle across independent CLI invocations."""

from __future__ import annotations

import fcntl
import json
import subprocess
from pathlib import Path
from typing import cast, final

from .support import CLI, WorktreesTestCase


@final
class AutomationTests(WorktreesTestCase):
    def request(
        self, *args: str, fails: bool = False, cwd: Path | None = None, **env: str
    ) -> dict[str, object]:
        result = self.run_cli(*args, "--json", cwd=cwd, stdin="yes\n", **env)
        self.assertEqual(result.returncode, int(fails), result.stderr)
        self.assertNotIn("Proceed?", result.stderr)
        data = cast(dict[str, object], json.loads(result.stdout))
        self.assertEqual(data["ok"], not fails)
        self.assertEqual(data["command"], args[0])
        if fails:
            self.assertNotIn("confirmation", data)
            self.assertIn("message", data)
        return data

    def preview(self, *args: str) -> str:
        plan = self.request(*args, "--dry-run")
        self.assertTrue(plan["can_proceed"])
        self.assertEqual(plan["effects"], {})
        return str(plan["confirmation"])

    def test_stage_then_show_existing_session(self) -> None:
        staged = self.request("new", "a1", REX_STUB_DOWN="1")
        self.assertEqual(staged["worktree"], self.label)
        self.assertEqual(staged["path"], str(self.worktree))
        self.assertEqual(staged["effects"], {"created": True, "registered": "repo"})
        self.assertEqual(self.rex_calls(), [])
        for created in (True, False):
            opened = self.request("open", "a1", REX_BLOCK="")
            self.assertEqual(
                opened["sessions"],
                [
                    {
                        "app": "rex",
                        "id": "session:new1",
                        "created": created,
                        "focused": True,
                    }
                ],
            )
        renamed = self.request("rename", "a1", "login")
        self.assertEqual(renamed["worktree"], "repo/login")
        self.assertEqual(renamed["path"], str(self.worktree))
        self.assertEqual(
            renamed["effects"],
            {"renamed_from": self.label, "relabeled": ["session:new1"]},
        )

    def test_background_open_reports_the_session_unfocused(self) -> None:
        _ = self.request("new", "a1")
        for created in (True, False):
            opened = self.request("open", "a1", "-b")
            session = {
                "app": "rex",
                "id": "session:new1",
                "created": created,
                "focused": False,
            }
            self.assertEqual(opened["sessions"], [session])
            self.assertEqual(
                opened["effects"],
                {"created_sessions": ["session:new1"]} if created else {},
            )
            self.assertEqual(self.performed(), [])

    def test_failed_open_and_failed_relabel_keep_completed_steps(self) -> None:
        result = self.request("new", "a1", "-o", fails=True, REX_STUB_DOWN="1")
        self.assertTrue(result["partial"])
        self.assertEqual(result["error"], "session_error")
        self.assertEqual(result["path"], str(self.worktree))
        self.assertTrue(self.worktree.exists())
        _ = self.request("open", self.label)
        failed = self.request(
            "rename", "a1", "login", fails=True, REX_STUB_FAIL_RENAME="1"
        )
        self.assertTrue(failed["partial"])
        self.assertEqual(failed["worktree"], "repo/login")
        self.assertEqual(failed["failed_sessions"], ["session:new1"])
        self.assertIn("login", self.workspace_names())
        self.assertEqual(self.sessions()[-1]["label"], self.label)

    def test_omitting_names_never_picks_or_uses_current(self) -> None:
        self.new_worktree()
        for cwd in (self.worktree, self.repo):
            for args in (
                ["open"],
                ["rename", "b"],
                ["reset"],
                ["remove", "-c"],
                ["close"],
            ):
                refused = self.request(*args, cwd=cwd, fails=True)
                self.assertEqual(refused["error"], "target_required")
                self.assertEqual(self.rex_calls(), [])
        self.assertTrue(self.worktree.exists())

    def test_no_confirmation_from_stdin_or_wrong_action(self) -> None:
        _ = self.request("new", "a1")
        for command in ("reset", "remove", "close"):
            refused = self.request(command, "a1", fails=True)
            self.assertEqual(refused["error"], "confirmation_required")
        token = self.preview("remove", "a1")
        self.assertEqual(token, self.preview("remove", self.label))
        for args in (["remove", "-c"], ["close"], ["reset"]):
            stale = self.request(*args, "a1", "--confirm", token, fails=True)
            self.assertEqual(stale["error"], "stale_confirmation")
        self.assertTrue(self.worktree.is_dir())
        removed = self.request("remove", self.label, "--confirm", token)
        self.assertEqual(removed["effects"], {"removed": True})
        missing = self.request("remove", "a1", "--confirm", token, fails=True)
        self.assertEqual(missing["error"], "stale_confirmation")
        self.assertFalse(self.worktree.exists())

    def test_replaced_sessions_invalidate_close_and_combined_removal(self) -> None:
        self.new_worktree()
        close = self.preview("close", "a1")
        remove = self.preview("remove", "a1", "-c")
        replacement = [{"session_id": "session:new2", "label": self.label}]
        self.set_rex(sessions=replacement, clients=[])
        for args in (
            ["close", "a1", "--confirm", close],
            ["remove", "-c", "a1", "--confirm", remove],
        ):
            stale = self.request(*args, fails=True)
            self.assertEqual(stale["error"], "stale_confirmation")
            self.assertEqual(self.sessions(), replacement)
        token = self.preview("close", "a1")
        closed = self.request("close", "a1", "--confirm", token)
        self.assertEqual(closed["effects"], {"closed": ["session:new2"]})
        self.assertTrue(self.worktree.exists())

    def test_replaced_checkout_at_same_path_invalidates_token(self) -> None:
        _ = self.request("new", "a1")
        token = self.preview("remove", "a1")
        _ = self.run_ok("remove", "a1")
        _ = self.request("new", "a1")
        stale = self.request("remove", "a1", "--confirm", token, fails=True)
        self.assertEqual(stale["error"], "stale_confirmation")
        self.assertTrue(self.worktree.is_dir())

    def test_reset_binds_both_revisions_and_preserves_session(self) -> None:
        self.new_worktree()
        before = self.sessions()
        token = self.preview("reset", "a1")
        _ = self.jj(self.worktree, "new", "trunk()")
        changed = self.request("reset", "a1", "--confirm", token, fails=True)
        self.assertEqual(changed["error"], "stale_confirmation")
        plan = self.request("reset", "a1", "--dry-run")
        self.assertEqual(plan["current"], self.commit(self.worktree, "@"))
        self.assertEqual(plan["destination"], self.commit(self.repo, "trunk()"))
        _ = self.jj(self.repo, "commit", "-m", "move trunk")
        _ = self.jj(self.repo, "bookmark", "move", "main", "--to", "@-")
        _ = self.jj(self.repo, "git", "push", "--bookmark", "main")
        stale = self.request(
            "reset", "a1", "--confirm", str(plan["confirmation"]), fails=True
        )
        self.assertEqual(stale["error"], "stale_confirmation")
        reset = self.request("reset", "a1", "--confirm", self.preview("reset", "a1"))
        self.assertEqual(reset["effects"], {"reset": True})
        self.assertEqual(
            self.commit(self.worktree, "@-"), self.commit(self.repo, "trunk()")
        )
        self.assertEqual(self.sessions(), before)

    def test_blocked_preview_and_late_edit_keep_sessions(self) -> None:
        self.new_worktree()
        token = self.preview("remove", "a1", "-c")
        _ = (self.worktree / "edited").write_text("edit")
        blocked = self.request(
            "remove",
            "a1",
            "--dry-run",
            fails=True,
            FAKE_LSOF_OUTPUT=f"p777\nR1\ncnode\nn{self.worktree}\n",
        )
        self.assertFalse(blocked["can_proceed"])
        self.assertEqual(
            blocked["blockers"], ["open_sessions", "running_processes", "unsaved_work"]
        )
        reset = self.request("reset", "a1", "--dry-run", fails=True)
        self.assertEqual(reset["blockers"], ["unsaved_work"])
        refused = self.request("remove", "a1", "-c", "--confirm", token, fails=True)
        self.assertEqual(refused["error"], "blocked")
        self.assertEqual(self.sessions()[-1]["label"], self.label)

    def test_worker_reports_closed_sessions_even_when_deletion_fails(self) -> None:
        self.new_worktree()
        plan = self.request("remove", "a1", "-c", "--dry-run")
        self.assertEqual(plan["sessions_to_close"], ["session:new1"])
        failed = self.request(
            "remove",
            "a1",
            "-c",
            "--confirm",
            str(plan["confirmation"]),
            fails=True,
            REX_STUB_ON_CLOSE_EDIT=str(self.worktree / "edited"),
        )
        self.assertTrue(failed["partial"])
        self.assertEqual(failed["blockers"], ["unsaved_work"])
        self.assertEqual(failed["effects"], {"closed": ["session:new1"]})
        self.assertTrue(self.worktree.exists())

    def test_confirmed_removal_deletes_only_after_close(self) -> None:
        self.new_worktree()
        token = self.preview("remove", "a1", "--close")
        result = self.request("remove", "a1", "-c", "--confirm", token)
        self.assertEqual(
            result["effects"], {"closed": ["session:new1"], "removed": True}
        )
        self.assertFalse(self.worktree.exists())

    def test_unidentified_sessions_cannot_be_confirmed(self) -> None:
        _ = self.request("new", "a1")
        self.set_rex(sessions=[{"label": self.label, "session_id": ""}], clients=[])
        self.assertTrue(self.ls_json()[0]["open_errors"])
        refused = self.request("remove", "a1", "-c", "--dry-run", fails=True)
        self.assertEqual(refused["error"], "session_error")
        self.assertFalse(refused["can_proceed"])

    def test_surviving_process_is_reported_after_close(self) -> None:
        self.new_worktree()
        token = self.preview("remove", "a1", "--close")
        failed = self.request(
            "remove",
            "a1",
            "-c",
            "--confirm",
            token,
            fails=True,
            FAKE_LSOF_OUTPUT=f"p777\nR1\ncnode\nn{self.worktree}\n",
        )
        self.assertEqual(failed["blockers"], ["running_processes"])
        self.assertEqual(failed["effects"], {"closed": ["session:new1"]})
        self.assertTrue(self.worktree.is_dir())

    def test_unreadable_registry_still_returns_one_object(self) -> None:
        self.registry().parent.mkdir(parents=True, exist_ok=True)
        for contents in (
            b"\xff",
            b'{"repositories":{"bad":{"path":"~unknownuser01234/foo"}}}',
        ):
            _ = self.registry().write_bytes(contents)
            failed = self.request("open", "a1", fails=True)
            self.assertIn("registry", str(failed["message"]))
            plan = self.request("remove", "a1", "--dry-run", fails=True)
            self.assertFalse(plan["can_proceed"])
            listed = self.run_cli("list", "--current", "--json")
            self.assertEqual(listed.returncode, 1)
            self.assertEqual(json.loads(listed.stdout)["error"], "inventory_failed")

    def test_new_does_not_claim_another_callers_registration(self) -> None:
        self.registry().parent.mkdir(parents=True, exist_ok=True)
        with self.registry().with_suffix(".json.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            waiting = subprocess.Popen(
                [CLI, "new", "default", "--json"],
                cwd=self.repo,
                env=self.env,
                text=True,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            self.addCleanup(waiting.wait)
            self.addCleanup(waiting.kill)
            with self.assertRaises(subprocess.TimeoutExpired):
                _ = waiting.wait(timeout=3)
            _ = self.registry().write_text(
                json.dumps({"repositories": {"repo": {"path": str(self.repo)}}})
            )
        stdout, stderr = waiting.communicate(timeout=120)
        self.assertEqual(waiting.returncode, 1, stderr)
        result = json.loads(stdout)
        self.assertFalse(result["partial"])
        self.assertEqual(result["effects"], {})

    def test_session_membership_must_be_known_before_cleanup(self) -> None:
        _ = self.request("new", "a1")
        self.set_rex(sessions=[{"label": "", "session_id": "session:u"}], clients=[])
        token = self.preview("remove", "a1")
        for session in (
            {"session_id": "session:u"},
            {"session_id": "session:u", "label": 123},
        ):
            _ = self.state.write_text(
                json.dumps({"sessions": [session], "clients": []})
            )
            self.assertTrue(self.ls_json()[0]["open_errors"])
            _ = self.request("open", "a1", fails=True)
            failure = self.request("remove", "a1", "--dry-run", fails=True)
            self.assertFalse(failure["can_proceed"])
            _ = self.request("remove", "a1", "--confirm", token, fails=True)
            self.assertTrue(self.worktree.exists())

    def test_lost_client_leaves_focus_unknown_after_creation(self) -> None:
        failed = self.request("new", "a1", "-o", fails=True, REX_STUB_FAIL_FOCUS="1")
        self.assertTrue(failed["partial"])
        self.assertEqual(
            failed["sessions"],
            [{"app": "rex", "id": "session:new1", "created": True, "focused": None}],
        )

    def test_text_confirm_also_skips_the_prompt(self) -> None:
        self.new_worktree()
        token = self.preview("remove", "a1", "--close")
        result = self.run_ok("remove", "-c", "a1", "--confirm", token)
        self.assertNotIn("Proceed?", result.stderr)
        self.assertFalse(self.worktree.exists())
