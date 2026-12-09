from __future__ import annotations

import contextlib
import io
import os
import subprocess
import unittest
from collections.abc import MutableMapping
from contextlib import AbstractContextManager
from pathlib import Path
from tempfile import TemporaryDirectory
from typing import override
from unittest import mock

from jjx.commands import pull as cli


def run(*arguments: str, cwd: Path) -> str:
    """Run a command in CWD, failing the test on error, and return its stdout."""
    result = subprocess.run(arguments, cwd=cwd, check=False, capture_output=True)
    if result.returncode != 0:
        raise AssertionError(
            f"{arguments} failed: {result.stderr.decode(errors='replace')}"
        )
    return result.stdout.decode()


class PullTests(unittest.TestCase):
    """Verify `jjx pull` against a bare origin, a teammate clone, and a local clone.

    The teammate publishes to origin; the local clone is where `pull` runs.
    """

    root: Path
    origin: Path
    teammate: Path
    local: Path

    @override
    def setUp(self) -> None:
        """Create origin with one commit on main, and clone it twice."""
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        _ = (self.root / "config.toml").write_text("")
        environment: AbstractContextManager[MutableMapping[str, str]] = mock.patch.dict(
            os.environ,
            {
                "GIT_CONFIG_GLOBAL": os.devnull,
                "GIT_CONFIG_NOSYSTEM": "1",
                "JJ_CONFIG": str(self.root / "config.toml"),
                "JJ_USER": "Test User",
                "JJ_EMAIL": "test@example.com",
                "XDG_CONFIG_HOME": str(self.root / ".config"),
            },
        )
        _ = self.enterContext(environment)
        self.origin = self.root / "origin.git"
        _ = run("git", "init", "--bare", "-b", "main", str(self.origin), cwd=self.root)
        self.teammate = self.root / "teammate"
        _ = run("jj", "git", "init", str(self.teammate), cwd=self.root)
        _ = run(
            "jj", "git", "remote", "add", "origin", str(self.origin), cwd=self.teammate
        )
        self.publish("main", "base", parent="root()")
        self.local = self.root / "local"
        _ = run("jj", "git", "clone", str(self.origin), str(self.local), cwd=self.root)

    def publish(self, bookmark: str, message: str, *, parent: str) -> None:
        """As the teammate, commit MESSAGE on PARENT and push BOOKMARK to it."""
        _ = run("jj", "new", parent, "-m", message, cwd=self.teammate)
        _ = (self.teammate / message).write_text(f"{message}\n")
        _ = run("jj", "bookmark", "set", bookmark, "-r", "@", cwd=self.teammate)
        _ = run("jj", "git", "push", "-b", bookmark, cwd=self.teammate)

    def commit_locally(self, message: str, *, parent: str) -> None:
        """Commit MESSAGE in the local clone on top of PARENT."""
        _ = run("jj", "new", parent, "-m", message, cwd=self.local)
        _ = (self.local / message).write_text(f"{message}\n")

    def track(self, bookmark: str) -> None:
        """Fetch, then track BOOKMARK@origin in the local clone."""
        _ = run("jj", "git", "fetch", cwd=self.local)
        _ = run(
            "jj", "bookmark", "track", bookmark, "--remote", "origin", cwd=self.local
        )

    def described(self, message: str) -> str:
        """Return a revset selecting exactly the one commit described MESSAGE."""
        return f'exactly(description(exact:"{message}\\n"), 1)'

    def parent(self, message: str) -> str:
        """Return the description of the local commit described MESSAGE's parent."""
        return run(
            "jj", "log", "--no-graph", "-r", f"{self.described(message)}-",
            "-T", "description.first_line()", cwd=self.local,
        )  # fmt: skip

    def commit_id(self, message: str) -> str:
        """Return the commit ID of the local commit described MESSAGE."""
        return run(
            "jj", "log", "--no-graph", "-r", self.described(message),
            "-T", "commit_id", cwd=self.local,
        )  # fmt: skip

    def push_locally(self, bookmark: str) -> None:
        """Point BOOKMARK at the local @ and push it to origin."""
        _ = run("jj", "bookmark", "set", bookmark, "-r", "@", cwd=self.local)
        _ = run("jj", "git", "push", "-b", bookmark, cwd=self.local)

    def amend_locally(self, message: str) -> None:
        """Rewrite the local commit described MESSAGE by adding a file to it."""
        _ = run("jj", "edit", self.described(message), cwd=self.local)
        _ = (self.local / f"{message}-amended").write_text("amended\n")
        _ = run("jj", "new", cwd=self.local)

    def divergent(self) -> str:
        """Return the descriptions of the visible divergent local commits."""
        return run(
            "jj", "log", "--no-graph", "-r", "visible() & divergent()",
            "-T", 'description.first_line() ++ "\\n"', cwd=self.local,
        )  # fmt: skip

    def pull(self) -> int:
        """Run the pull in the local clone, hiding its progress output."""
        with contextlib.redirect_stderr(io.StringIO()):
            return cli.pull(cwd=self.local)

    def test_work_on_trunk_moves_onto_the_new_trunk(self) -> None:
        self.commit_locally("mine", parent="main")
        self.publish("main", "upstream", parent="main")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.parent("mine"), "upstream")

    def test_work_on_a_teammate_branch_follows_its_new_tip(self) -> None:
        self.publish("feature", "theirs-1", parent="main")
        self.track("feature")
        self.commit_locally("mine", parent="feature")
        published = self.commit_id("theirs-1")
        self.publish("feature", "theirs-2", parent="feature")
        self.publish("main", "upstream", parent="main")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.parent("mine"), "theirs-2")
        self.assertEqual(self.commit_id("theirs-1"), published)

    def test_a_pushed_branch_behind_trunk_stays(self) -> None:
        self.publish("feature", "theirs", parent="main")
        self.track("feature")
        self.commit_locally("mine", parent="feature")
        published = self.commit_id("theirs")
        self.publish("main", "upstream", parent="main")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.parent("mine"), "theirs")
        self.assertEqual(self.commit_id("theirs"), published)

    def test_a_force_pushed_branch_stops_without_moving_anything(self) -> None:
        self.publish("feature", "theirs", parent="main")
        self.track("feature")
        self.commit_locally("mine", parent="feature")
        _ = run("jj", "abandon", "feature", cwd=self.teammate)
        self.publish("feature", "rewritten", parent="main")

        with self.assertRaisesRegex(cli.PullError, "no longer contains its base"):
            _ = self.pull()

        # The fetch drops the abandoned commit and moves "mine" to its parent.
        self.assertEqual(self.parent("mine"), "base")

    def test_branches_with_different_tips_stop_and_name_them(self) -> None:
        self.publish("shared", "shared", parent="main")
        self.publish("one", "one", parent="shared")
        self.publish("two", "two", parent="shared")
        _ = run("jj", "bookmark", "delete", "shared", cwd=self.teammate)
        _ = run("jj", "git", "push", "--deleted", cwd=self.teammate)
        self.track("one")
        self.track("two")
        self.commit_locally("mine", parent="one-")
        before = self.commit_id("mine")

        with self.assertRaisesRegex(cli.PullError, r"\(one@origin; two@origin\)"):
            _ = self.pull()

        self.assertEqual(self.commit_id("mine"), before)

    def test_an_amended_pushed_branch_with_nothing_new_stays(self) -> None:
        self.commit_locally("first", parent="main")
        self.commit_locally("second", parent="@")
        self.push_locally("pr")
        self.amend_locally("second")
        amended = self.commit_id("second")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.commit_id("second"), amended)
        self.assertEqual(self.parent("second"), "first")
        self.assertEqual(self.divergent(), "")

    def test_an_amended_pushed_branch_stays_when_trunk_moves(self) -> None:
        self.commit_locally("mine", parent="main")
        self.push_locally("pr")
        self.amend_locally("mine")
        amended = self.commit_id("mine")
        self.publish("main", "upstream", parent="main")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.commit_id("mine"), amended)
        self.assertEqual(self.parent("mine"), "base")

    def test_an_amended_branch_the_remote_moved_stops(self) -> None:
        self.publish("feature", "theirs", parent="main")
        self.track("feature")
        self.commit_locally("mine", parent="feature")
        self.push_locally("feature")
        self.amend_locally("mine")
        amended = self.commit_id("mine")
        _ = run("jj", "git", "fetch", cwd=self.teammate)
        self.publish("feature", "more", parent="feature@origin")

        with self.assertRaisesRegex(
            cli.PullError, "rewrites pushed commits of feature@origin"
        ):
            _ = self.pull()

        # The fetch brings back the pushed "mine" under "more", beside the amended one.
        mine = run(
            "jj", "log", "--no-graph", "-r", 'description(exact:"mine\\n")',
            "-T", 'commit_id ++ "\\n"', cwd=self.local,
        )  # fmt: skip
        self.assertIn(amended, mine.splitlines())

    def test_up_to_date_changes_nothing(self) -> None:
        self.commit_locally("mine", parent="main")
        before = self.commit_id("mine")

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.commit_id("mine"), before)

    def test_work_on_an_upstream_trunk_fetches_that_remote(self) -> None:
        upstream = self.root / "upstream.git"
        _ = run("git", "init", "--bare", "-b", "main", str(upstream), cwd=self.root)
        for clone in (self.teammate, self.local):
            _ = run("jj", "git", "remote", "add", "upstream", str(upstream), cwd=clone)
        # A clone sets trunk() to its own remote's main; a fork sets it to upstream.
        _ = run("jj", "config", "set", "--repo", 'revset-aliases."trunk()"',
                "main@upstream", cwd=self.local)  # fmt: skip
        _ = run("jj", "bookmark", "track", "main", "--remote", "upstream",
                cwd=self.teammate)  # fmt: skip
        _ = run("jj", "git", "push", "--remote", "upstream", "-b", "main",
                cwd=self.teammate)  # fmt: skip
        _ = run("jj", "git", "fetch", "--remote", "upstream", cwd=self.local)
        self.commit_locally("mine", parent="main@upstream")
        _ = run("jj", "new", "main", "-m", "upstream", cwd=self.teammate)
        _ = (self.teammate / "upstream").write_text("upstream\n")
        _ = run("jj", "bookmark", "set", "main", "-r", "@", cwd=self.teammate)
        _ = run("jj", "git", "push", "--remote", "upstream", "-b", "main",
                cwd=self.teammate)  # fmt: skip

        self.assertEqual(self.pull(), 0)

        self.assertEqual(self.parent("mine"), "upstream")

    def test_main_pulls_the_workspace_jj_util_exec_names(self) -> None:
        self.commit_locally("mine", parent="main")
        self.publish("main", "upstream", parent="main")
        _ = self.enterContext(contextlib.chdir(self.root))
        _ = self.enterContext(
            mock.patch.dict(os.environ, {"JJ_WORKSPACE_ROOT": str(self.local)})
        )

        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(cli.main([]), 0)

        self.assertEqual(self.parent("mine"), "upstream")

    def test_arguments_are_rejected(self) -> None:
        with (
            contextlib.redirect_stderr(io.StringIO()),
            self.assertRaises(SystemExit) as raised,
        ):
            _ = cli.main(["origin"])

        self.assertEqual(raised.exception.code, 2)


if __name__ == "__main__":
    _ = unittest.main()
