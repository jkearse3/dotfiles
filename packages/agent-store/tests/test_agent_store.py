#!/usr/bin/env python3
"""Tests agent-store against real Git and jj repositories and stub executables.

`AGENT_STORE_PROGRAM` selects the program under test; it defaults to the
script next to this directory. Real `git` and `jj` must be on PATH, so a
missing tool fails the suite rather than silently skipping what depends on it.
"""

from __future__ import annotations

import os
import shutil
import stat
import subprocess
import sys
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from typing import final, override


PROGRAM = Path(
    os.environ.get("AGENT_STORE_PROGRAM", Path(__file__).parents[1] / "agent-store.py")
)
REAL_GIT = shutil.which("git")
REAL_JJ = shutil.which("jj")
TIMESTAMP = "2026-01-02-030405"
USAGE_STATUS = 2


class AgentStoreCase(unittest.TestCase):
    """Runs agent-store from a directory unrelated to every fixture.

    Every call passes an explicit --workspace, so running from elsewhere proves
    the target never comes from the caller's working directory. Git and jj read
    only configuration the case writes, so the user's signing or hooks cannot
    affect fixtures.
    """

    root: Path
    outside: Path
    stub_bin: Path
    env: dict[str, str]

    @override
    def setUp(self) -> None:
        if REAL_GIT is None or REAL_JJ is None:
            self.fail("git and jj are required on PATH")

        temporary_directory = TemporaryDirectory()
        self.addCleanup(temporary_directory.cleanup)
        self.root = Path(temporary_directory.name).resolve()
        self.outside = self.root / "outside cwd"
        self.outside.mkdir()
        self.stub_bin = self.root / "stub bin"
        self.stub_bin.mkdir()

        jj_config = self.root / "jj-config.toml"
        _ = jj_config.write_text(
            'user.name = "Test"\nuser.email = "test@example.com"\n'
        )
        git_config = self.root / "gitconfig"
        _ = git_config.write_text("[user]\n\tname = Test\n\temail = test@example.com\n")
        self.env = {
            key: value
            for key, value in os.environ.items()
            if key != "AGENT_STORE_TIMESTAMP"
        }
        self.env.update(
            {
                "JJ_CONFIG": str(jj_config),
                "GIT_CONFIG_GLOBAL": str(git_config),
                "GIT_CONFIG_NOSYSTEM": "1",
                "PATH": f"{self.stub_bin}{os.pathsep}{os.environ.get('PATH', '')}",
            }
        )

    def store(
        self, *arguments: str, cwd: Path | None = None, timestamp: str | None = None
    ) -> subprocess.CompletedProcess[str]:
        """Runs agent-store; the time limit turns a hang, such as a reservation
        retrying forever, into a failure instead of a stalled build."""
        env = dict(self.env)
        if timestamp is not None:
            env["AGENT_STORE_TIMESTAMP"] = timestamp
        return subprocess.run(
            [str(PROGRAM), *arguments],
            cwd=cwd if cwd is not None else self.outside,
            env=env,
            capture_output=True,
            text=True,
            timeout=30,
            check=False,
        )

    def tool(self, *arguments: str, cwd: Path | None = None) -> str:
        """Runs a real git or jj command and returns its standard output."""
        return subprocess.run(
            arguments,
            cwd=cwd if cwd is not None else self.outside,
            env=self.env,
            capture_output=True,
            text=True,
            check=True,
        ).stdout

    def stub(self, name: str, source: str) -> None:
        """Puts a Python program named `name` first on agent-store's PATH."""
        path = self.stub_bin / name
        _ = path.write_text(f"#!{sys.executable}\nimport os, sys\n{source}")
        path.chmod(path.stat().st_mode | stat.S_IXUSR)

    def assert_stored(
        self, result: subprocess.CompletedProcess[str], expected: Path
    ) -> None:
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(f"{expected}\n", result.stdout)

    def assert_fails(
        self,
        result: subprocess.CompletedProcess[str],
        status: int,
        reason: str | None = None,
    ) -> None:
        self.assertEqual(status, result.returncode, result.stderr)
        self.assertEqual("", result.stdout)
        if reason is not None:
            self.assertIn(reason, result.stderr)

    def make_jj_non_colocated(self, name: str) -> Path:
        """Creates a jj repository at <dir>/default with a second workspace at
        <dir>/second, neither of which is a Git work tree, and returns <dir>."""
        directory = self.root / name
        directory.mkdir()
        _ = self.tool("jj", "git", "init", "--no-colocate", str(directory / "default"))
        _ = self.tool(
            "jj",
            "-R",
            str(directory / "default"),
            "workspace",
            "add",
            "--no-colocate",
            "--name",
            "second",
            str(directory / "second"),
        )
        inside = subprocess.run(
            [
                "git",
                "-C",
                str(directory / "second"),
                "rev-parse",
                "--is-inside-work-tree",
            ],
            env=self.env,
            capture_output=True,
            check=False,
        )
        self.assertNotEqual(0, inside.returncode, "fixture must not be a Git work tree")
        return directory

    def make_jj_colocated(self, name: str) -> Path:
        """Creates a colocated jj repository at <dir>/default with a second
        colocated workspace at <dir>/second, a Git linked worktree."""
        directory = self.root / name
        directory.mkdir()
        _ = self.tool("jj", "git", "init", "--colocate", str(directory / "default"))
        _ = self.tool(
            "jj",
            "-R",
            str(directory / "default"),
            "workspace",
            "add",
            "--colocate",
            "--name",
            "second",
            str(directory / "second"),
        )
        self.assertEqual(
            "true\n",
            self.tool(
                "git",
                "-C",
                str(directory / "second"),
                "rev-parse",
                "--is-inside-work-tree",
            ),
        )
        return directory

    def make_git(self, name: str) -> Path:
        """Creates a Git repository at <dir>/main with a linked worktree at
        <dir>/linked."""
        directory = self.root / name
        directory.mkdir()
        _ = self.tool("git", "init", "-q", str(directory / "main"))
        _ = self.tool(
            "git",
            "-C",
            str(directory / "main"),
            "commit",
            "-q",
            "--allow-empty",
            "-m",
            "initial",
        )
        _ = self.tool(
            "git",
            "-C",
            str(directory / "main"),
            "worktree",
            "add",
            "-q",
            "--detach",
            str(directory / "linked"),
        )
        return directory

    def assert_jj_untracked(self, *workspaces: Path) -> None:
        """Asserts that no jj workspace reports any .agent/ path as a change."""
        for workspace in workspaces:
            self.assertNotIn(".agent/", self.tool("jj", "-R", str(workspace), "status"))
            self.assertNotIn(
                ".agent/", self.tool("jj", "-R", str(workspace), "diff", "--summary")
            )

    def assert_git_clean(self, *worktrees: Path) -> None:
        for worktree in worktrees:
            self.assertEqual(
                "", self.tool("git", "-C", str(worktree), "status", "--porcelain")
            )


@final
class ResolveRootTests(AgentStoreCase):
    def test_non_colocated_jj_resolves_to_the_default_workspace(self) -> None:
        repo = self.make_jj_non_colocated("non colocated")

        self.assert_stored(
            self.store("root", "--workspace", str(repo / "second")), repo / "default"
        )

    def test_git_resolves_to_the_main_worktree(self) -> None:
        repo = self.make_git("plain git")

        self.assert_stored(
            self.store("root", "--workspace", str(repo / "linked")), repo / "main"
        )

    def test_colocated_jj_resolves_through_git_without_running_jj(self) -> None:
        repo = self.make_jj_colocated("colocated")
        marker = self.root / "jj ran"
        self.stub("jj", f"open({str(marker)!r}, 'w').close()\nsys.exit(1)\n")

        self.assert_stored(
            self.store("root", "--workspace", str(repo / "second")), repo / "default"
        )
        self.assertFalse(marker.exists(), "jj ran for a colocated repository")

    def test_ambiguous_jj_workspaces_are_rejected_without_creating_a_store(
        self,
    ) -> None:
        repo = self.make_jj_non_colocated("ambiguous")
        _ = self.tool(
            "jj", "-R", str(repo / "default"), "workspace", "rename", "renamed"
        )

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "second"), "tool"), 3
        )
        self.assertFalse((repo / "default" / ".agent").exists())
        self.assertFalse((repo / "second" / ".agent").exists())

    def test_directory_outside_any_repository_is_rejected(self) -> None:
        not_repo = self.root / "not a repo"
        not_repo.mkdir()

        self.assert_fails(
            self.store("root", "--workspace", str(not_repo)),
            USAGE_STATUS,
            "not inside a Git worktree or jj workspace",
        )

    def test_bare_git_repository_is_rejected(self) -> None:
        bare = self.root / "bare repo.git"
        _ = self.tool("git", "init", "-q", "--bare", str(bare))

        self.assert_fails(self.store("root", "--workspace", str(bare)), USAGE_STATUS)

    def test_nonexistent_workspace_is_an_operational_error(self) -> None:
        self.assert_fails(
            self.store("dir", "--workspace", str(self.root / "does not exist"), "tool"),
            1,
        )

    def test_non_directory_workspace_is_an_operational_error(self) -> None:
        not_dir = self.root / "a file"
        not_dir.touch()

        self.assert_fails(self.store("root", "--workspace", str(not_dir)), 1)


@final
class MockJjDiscoveryTests(AgentStoreCase):
    """jj discovery edge cases, with jj replaced by a stub that answers only the
    queries agent-store makes: `--ignore-working-copy -R <workspace> workspace
    root|list ...`."""

    workspace: Path

    @override
    def setUp(self) -> None:
        super().setUp()
        self.workspace = self.root / "mock ws"
        self.workspace.mkdir()
        self.stub("git", "sys.exit(1)\n")

    def stub_jj(self, answers: dict[tuple[str, str], str]) -> None:
        """Answers `workspace <query> [<first option>]` from `answers`, keyed by
        query and first option, and fails every other invocation."""
        self.stub(
            "jj",
            f"answers = {answers!r}\n"
            + "args = sys.argv[1:]\n"
            + "if args[:2] != ['--ignore-working-copy', '-R'] or args[3:4] != ['workspace']:\n"
            + "    sys.exit(1)\n"
            + "key = (args[4], args[5] if len(args) > 5 else '')\n"
            + "if key not in answers:\n"
            + "    sys.exit(1)\n"
            + "print(answers[key])\n",
        )

    def root_of_mock(self) -> subprocess.CompletedProcess[str]:
        return self.store("root", "--workspace", str(self.workspace))

    def test_default_workspace_wins(self) -> None:
        self.stub_jj(
            {("root", ""): "/work/current", ("root", "--name"): "/work/default"}
        )

        self.assert_stored(self.root_of_mock(), Path("/work/default"))

    def test_sole_workspace_is_its_own_store(self) -> None:
        self.stub_jj({("root", ""): "/work/sole", ("list", "-T"): "solo"})

        self.assert_stored(self.root_of_mock(), Path("/work/sole"))

    def test_several_workspaces_without_default_are_ambiguous(self) -> None:
        self.stub_jj({("root", ""): "/work/current", ("list", "-T"): "one\ntwo"})

        self.assert_fails(self.root_of_mock(), 3)

    def test_failing_workspace_root_is_outside_any_workspace(self) -> None:
        self.stub_jj({})

        self.assert_fails(self.root_of_mock(), USAGE_STATUS)


@final
class PrepareStoreTests(AgentStoreCase):
    def test_preparing_from_another_jj_workspace_does_not_snapshot_the_default(
        self,
    ) -> None:
        # A fresh fixture, so no earlier jj command has snapshotted the file.
        repo = self.make_jj_non_colocated("fresh jj")
        _ = (repo / "default" / "untracked.txt").write_text("untracked\n")
        operations_before = self.count_operations(repo / "default")

        result = self.store("dir", "--workspace", str(repo / "second"), "tool")

        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual(operations_before, self.count_operations(repo / "default"))

    def count_operations(self, workspace: Path) -> int:
        operations = self.tool(
            "jj",
            "--ignore-working-copy",
            "-R",
            str(workspace),
            "op",
            "log",
            "--no-graph",
            "-T",
            'id ++ "\\n"',
        )
        return len(operations.splitlines())

    def test_non_colocated_jj_store_is_untracked_and_ignores_everything(self) -> None:
        repo = self.make_jj_non_colocated("non colocated")
        store = repo / "default" / ".agent" / "tool"

        result = self.store("dir", "--workspace", str(repo / "second"), "tool")

        self.assert_stored(result, store)
        self.assertNotIn("No matching entries", result.stderr)
        self.assertEqual("*\n", (store / ".gitignore").read_text())
        _ = (store / "state.md").write_text("state\n")
        self.assert_jj_untracked(repo / "default", repo / "second")

        self.assert_stored(
            self.store("dir", "--workspace", str(repo / "default"), "tool"), store
        )
        self.assertEqual("state\n", (store / "state.md").read_text())

    def test_colocated_jj_store_is_under_the_main_worktree(self) -> None:
        repo = self.make_jj_colocated("colocated")
        store = repo / "default" / ".agent" / "tool"

        self.assert_stored(
            self.store("dir", "--workspace", str(repo / "second"), "tool"), store
        )
        _ = (store / "state.md").write_text("state\n")
        self.assert_jj_untracked(repo / "default", repo / "second")

    def test_git_store_is_under_the_main_worktree_and_out_of_status(self) -> None:
        repo = self.make_git("plain git")
        store = repo / "main" / ".agent" / "tool"

        self.assert_stored(
            self.store("dir", "--workspace", str(repo / "linked"), "tool"), store
        )
        _ = (store / "state.md").write_text("state\n")
        self.assert_git_clean(repo / "main", repo / "linked")

    def test_store_follows_workspace_not_the_callers_repository(self) -> None:
        git_repo = self.make_git("plain git")
        jj_repo = self.make_jj_non_colocated("non colocated")

        result = self.store(
            "dir", "--workspace", str(jj_repo / "second"), "tool", cwd=git_repo / "main"
        )

        self.assert_stored(result, jj_repo / "default" / ".agent" / "tool")

    def test_git_tracked_store_is_rejected(self) -> None:
        repo = self.make_git("git tracked")
        tracked = repo / "main" / ".agent" / "tool" / "existing.md"
        tracked.parent.mkdir(parents=True)
        _ = tracked.write_text("tracked\n")
        _ = self.tool("git", "-C", str(repo / "main"), "add", ".agent/tool/existing.md")
        _ = self.tool("git", "-C", str(repo / "main"), "commit", "-qm", "tracked")

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "linked"), "tool"),
            1,
            "must be entirely untracked",
        )

    def test_jj_tracked_store_is_rejected_from_another_workspace(self) -> None:
        # Checking from another workspace and an unrelated cwd requires a
        # root-relative fileset.
        repo = self.make_jj_non_colocated("jj tracked")
        tracked = repo / "default" / ".agent" / "tool" / "existing.md"
        tracked.parent.mkdir(parents=True)
        _ = tracked.write_text("tracked\n")
        _ = self.tool("jj", "-R", str(repo / "default"), "commit", "-m", "tracked")

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "second"), "tool"),
            1,
            "must be entirely untracked",
        )

    def test_ignore_file_that_does_not_ignore_everything_is_rejected(self) -> None:
        repo = self.make_git("partial ignore")
        ignore = repo / "main" / ".agent" / "tool" / ".gitignore"
        ignore.parent.mkdir(parents=True)
        _ = ignore.write_text("*\n*.tmp\n")

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "main"), "tool"),
            1,
            "must ignore everything with '*'",
        )

    def test_ignore_file_without_patterns_is_rejected(self) -> None:
        repo = self.make_git("empty ignore")
        ignore = repo / "main" / ".agent" / "tool" / ".gitignore"
        ignore.parent.mkdir(parents=True)
        _ = ignore.write_text("# nothing ignored\n\n")

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "main"), "tool"),
            1,
            "must ignore everything with '*'",
        )

    def test_ignore_file_with_comments_and_blank_lines_is_accepted(self) -> None:
        repo = self.make_git("commented ignore")
        store = repo / "main" / ".agent" / "tool"
        store.mkdir(parents=True)
        _ = (store / ".gitignore").write_text("# local state\n\n*")

        self.assert_stored(
            self.store("dir", "--workspace", str(repo / "main"), "tool"), store
        )

    def test_git_tracking_inspection_failure_is_reported(self) -> None:
        repo = self.make_git("plain git")
        self.stub(
            "git",
            "if 'ls-files' in sys.argv:\n"
            + "    sys.exit(1)\n"
            + f"os.execv({REAL_GIT!r}, [{REAL_GIT!r}, *sys.argv[1:]])\n",
        )

        self.assert_fails(
            self.store("dir", "--workspace", str(repo / "main"), "inspection"),
            1,
            "could not inspect Git tracking",
        )

    def test_jj_tracking_inspection_failure_is_reported(self) -> None:
        # A pure jj workspace: the stub resolves the workspace to itself and
        # fails every other query.
        workspace = self.root / "jj inspection"
        workspace.mkdir()
        self.stub("git", "sys.exit(1)\n")
        self.stub(
            "jj",
            "args = sys.argv[1:]\n"
            + "if args[:2] == ['--ignore-working-copy', '-R'] and args[3:5] == ['workspace', 'root']:\n"
            + f"    print({str(workspace)!r})\n"
            + "    sys.exit(0)\n"
            + "sys.exit(1)\n",
        )

        self.assert_fails(
            self.store("dir", "--workspace", str(workspace), "inspection"),
            1,
            "could not inspect jj tracking",
        )


@final
class NewEntryTests(AgentStoreCase):
    def test_file_entries_normalize_the_slug_and_suffix_taken_names(self) -> None:
        repo = self.make_git("plain git")
        notes = repo / "main" / ".agent" / "notes"

        def new_note() -> subprocess.CompletedProcess[str]:
            return self.store(
                "new",
                "--workspace",
                str(repo / "linked"),
                "notes",
                "Fast Note!",
                timestamp=TIMESTAMP,
            )

        first = notes / f"{TIMESTAMP}-fast-note.md"
        self.assert_stored(new_note(), first)
        self.assertEqual("", first.read_text())
        _ = first.write_text("note\n")

        self.assert_stored(new_note(), notes / f"{TIMESTAMP}-fast-note-2.md")
        self.assertEqual("note\n", first.read_text())
        self.assert_stored(new_note(), notes / f"{TIMESTAMP}-fast-note-3.md")
        self.assert_git_clean(repo / "main")

    def test_directory_entries_have_no_suffix_and_start_empty(self) -> None:
        repo = self.make_jj_non_colocated("non colocated")
        runs = repo / "default" / ".agent" / "implement"

        def new_run() -> subprocess.CompletedProcess[str]:
            return self.store(
                "new",
                "--workspace",
                str(repo / "second"),
                "--dir",
                "implement",
                "Fast Run",
                timestamp=TIMESTAMP,
            )

        first = runs / f"{TIMESTAMP}-fast-run"
        self.assert_stored(new_run(), first)
        self.assertTrue(first.is_dir())
        self.assertEqual([], list(first.iterdir()))
        self.assert_stored(new_run(), runs / f"{TIMESTAMP}-fast-run-2")
        self.assert_jj_untracked(repo / "default", repo / "second")

    def test_invalid_timestamp_is_rejected_without_an_entry(self) -> None:
        repo = self.make_git("plain git")

        self.assert_fails(
            self.store(
                "new",
                "--workspace",
                str(repo / "main"),
                "notes",
                "rejected",
                timestamp="../escape",
            ),
            1,
        )
        self.assertEqual([], list(repo.rglob("*rejected*")))

    def test_unwritable_store_stops_instead_of_retrying_suffixes(self) -> None:
        repo = self.make_git("plain git")
        notes = repo / "main" / ".agent" / "notes"
        self.assertEqual(
            0, self.store("dir", "--workspace", str(repo / "main"), "notes").returncode
        )
        entries_before = sorted(notes.iterdir())
        notes.chmod(0o555)
        self.addCleanup(notes.chmod, 0o755)

        kinds: list[list[str]] = [[], ["--dir"]]
        for kind in kinds:
            with self.subTest(kind=kind):
                result = self.store(
                    "new",
                    "--workspace",
                    str(repo / "main"),
                    *kind,
                    "notes",
                    "unwritable",
                    timestamp=TIMESTAMP,
                )
                self.assert_fails(result, 1, "could not reserve")
        self.assertEqual(entries_before, sorted(notes.iterdir()))


@final
class UsageTests(AgentStoreCase):
    """Usage errors exit 2 with empty stdout before any repository discovery."""

    def test_malformed_command_lines_are_usage_errors(self) -> None:
        repo = self.make_git("plain git")
        main = str(repo / "main")
        cases: dict[str, list[str]] = {
            "a missing command": [],
            "an unknown command": ["bogus", "--workspace", main],
            "--workspace without a value": ["dir", "--workspace"],
            "dir without a name": ["dir", "--workspace", main],
            "a name with path characters": ["dir", "--workspace", main, "../escape"],
            "a name with uppercase letters": ["dir", "--workspace", main, "Tool"],
            "root with extra arguments": ["root", "--workspace", main, "extra"],
            "new without a slug": ["new", "--workspace", main, "notes"],
            "a slug without letters or digits": [
                "new",
                "--workspace",
                main,
                "notes",
                "!!!",
            ],
            "new with extra arguments": [
                "new",
                "--workspace",
                main,
                "notes",
                "slug",
                "extra",
            ],
            "new with a name with path characters": [
                "new",
                "--workspace",
                main,
                "../escape",
                "slug",
            ],
            "new with an unknown option": [
                "new",
                "--workspace",
                main,
                "--bogus",
                "notes",
                "slug",
            ],
            "a relative workspace": ["dir", "--workspace", "relative/path", "tool"],
        }

        for description, arguments in cases.items():
            with self.subTest(description):
                result = self.store(*arguments)
                self.assert_fails(result, USAGE_STATUS)
                self.assertIn("usage: agent-store", result.stderr)
        self.assertFalse((repo / "main" / ".agent").exists())


if __name__ == "__main__":
    _ = unittest.main()
