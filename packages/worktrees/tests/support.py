"""The shared fixture: worktrees run against real jj repositories.

The rex, fzf, and lsof executables are fakes.
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from typing import cast, override

CLI = os.environ["WORKTREES_CLI"]

# A fake rex keeping sessions and clients in the JSON file $REX_STUB_STATE and
# logging each call's arguments as a JSON array line in $STUB_LOG. Every
# session's view is one tab holding two panes, whose block IDs are the
# session's ID followed by /1 and /2. With $REX_STUB_DOWN set, every call
# fails as when the Rex server is not running; with $REX_STUB_FAIL_RENAME set,
# renaming a session fails. Like Rex, it refuses a label over 128 characters.
FAKE_REX = """\
import json, os, sys

arguments = sys.argv[1:]
with open(os.environ["STUB_LOG"], "a") as log:
    log.write(json.dumps(arguments) + "\\n")
if os.environ.get("REX_STUB_DOWN"):
    print("error: could not connect to the Rex server", file=sys.stderr)
    sys.exit(1)
state_path = os.environ["REX_STUB_STATE"]
with open(state_path) as file:
    state = json.load(file)

def reply(value):
    print(json.dumps(value))

def check_label(label):
    if len(label) > 128:
        print("error: label must be at most 128 characters", file=sys.stderr)
        sys.exit(1)

match arguments:
    case ["ls", "--json"]:
        reply({"sessions": state["sessions"]})
    case ["new", label, "--cwd", _, "--json"]:
        check_label(label)
        session_id = f"session:new{len(state['sessions'])}"
        state["sessions"].append({"session_id": session_id, "label": label})
        reply({"session_id": session_id, "initial_windows": []})
    case ["kill", session_id]:
        if detached := os.environ.get("REX_STUB_REQUIRE_DETACHED"):
            if os.getsid(0) == int(detached) or os.getcwd() != "/":
                sys.exit("cleanup is still in the original session or directory")
        if edited := os.environ.get("REX_STUB_ON_CLOSE_EDIT"):
            with open(edited, "w") as file:
                file.write("late edit")
        state["sessions"] = [s for s in state["sessions"] if s["session_id"] != session_id]
    case ["session", "move", session_id, "--after", anchor]:
        if os.environ.get("REX_STUB_MOVE_FAIL"):
            sys.exit("session order is unavailable")
        sessions = state["sessions"]
        moved = next(s for s in sessions if s["session_id"] == session_id)
        sessions.remove(moved)
        index = next(i for i, s in enumerate(sessions) if s["session_id"] == anchor)
        sessions.insert(index + 1, moved)
    case ["session", "rename", session_id, label]:
        if os.environ.get("REX_STUB_FAIL_RENAME"):
            print("error: the session is busy", file=sys.stderr)
            sys.exit(1)
        check_label(label)
        for session in state["sessions"]:
            if session["session_id"] == session_id:
                session["label"] = label
    case ["api", "call", "client.list", _]:
        reply({"clients": state["clients"]})
    case ["api", "call", "client.perform", request]:
        if os.environ.get("REX_STUB_FAIL_FOCUS"):
            sys.exit("local client disconnected")
        reply({"performed_by": json.loads(request)["client_id"]})
    case ["api", "call", "session.view", request]:
        session_id = json.loads(request)["session_id"]
        blocks = [{"block_id": f"{session_id}/1"}, {"block_id": f"{session_id}/2"}]
        for block in blocks:
            block.update(creator_name="com.superlogical.terminal",
                         owner=os.environ.get("REX_STUB_OWNER", "client:local"))
        reply({"active_window_id": "w", "windows": [
            {"window_id": "w", "focused_block_id": blocks[1]["block_id"],
             "label": "Window 1", "layers": [{"blocks": blocks}]}]})
    case ["block", "inspect", _, "--json"]:
        reply({"block": {"owner": os.environ.get("REX_STUB_OWNER", "client:local")}})
    case ["block", "call", "-s", session_id, "-b", block_id, "process", "{}"]:
        if os.environ.get("REX_STUB_PROCESS_FAIL"):
            sys.exit(1)
        session = next(s for s in state["sessions"] if s["session_id"] == session_id)
        reply({"foreground": {"cwd": session.get("cwd", os.environ.get("REX_STUB_CWD", "/"))}})
    case _:
        print(f"fake rex: unexpected {arguments}", file=sys.stderr)
        sys.exit(2)

with open(state_path, "w") as file:
    json.dump(state, file)
"""

# A fake lsof printing $FAKE_LSOF_OUTPUT, lsof -F pcRn fields with {caller}
# standing for the process that ran it, or nothing; with $FAKE_LSOF_FAIL it
# fails as lsof does when it cannot list processes.
FAKE_LSOF = """\
import os, sys

if os.environ.get("FAKE_LSOF_FAIL"):
    print("lsof: cannot list processes", file=sys.stderr)
    sys.exit(1)
sys.stdout.write(os.environ.get("FAKE_LSOF_OUTPUT", "").replace("{caller}", str(os.getppid())))
"""

# A fake fzf printing the first input line containing $FAKE_FZF_PICK, or
# exiting 1 as fzf does when nothing matches.
FAKE_FZF = """\
import os, sys

for line in sys.stdin:
    if os.environ["FAKE_FZF_PICK"] in line:
        sys.stdout.write(line)
        sys.exit(0)
sys.exit(1)
"""

LOCAL_APP: dict[str, object] = {
    "client_id": "client:local",
    "info": {"kind": "app", "platform": "macos"},
    "principal": {"transport": "unix"},
    "connected_at": "2026-01-01T00:00:00Z",
}
REMOTE_APP: dict[str, object] = {
    "client_id": "client:remote",
    "info": {"kind": "app", "platform": "macos"},
    "principal": {"transport": "tailscale"},
    "connected_at": "2026-02-01T00:00:00Z",
}
CLI_CLIENT: dict[str, object] = {
    "client_id": "client:cli",
    "info": {"kind": "cli"},
    "principal": {"transport": "unix"},
    "connected_at": "2026-03-01T00:00:00Z",
}
UNRELATED_SESSION = {"session_id": "session:mine", "label": "dotfiles"}


class WorktreesTestCase(unittest.TestCase):
    """A temporary home, jj repository, and fake terminal apps for each test.

    Its helpers run worktrees in them.
    """

    @override
    def setUp(self) -> None:
        # Resolved, so paths the CLI resolves compare equal on macOS's
        # /var -> /private/var.
        self.root = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.root)
        home = self.root / "home"
        home.mkdir()
        stubs = self.root / "stubs"
        stubs.mkdir()
        for name, script in (
            ("rex", FAKE_REX),
            ("fzf", FAKE_FZF),
            ("lsof", FAKE_LSOF),
        ):
            stub = stubs / name
            _ = stub.write_text(f"#!{sys.executable}\n{script}")
            stub.chmod(0o755)
        self.log = self.root / "stub.log"
        self.state = self.root / "rex-state.json"
        self.repo = self.root / "repo"
        # Labels start with the name new registers the repository under, its
        # folder name.
        self.repo_name = "repo"
        # jjx puts the worktrees of a repository outside the home directory
        # under ~/.worktrees/_.
        self.repo_folder = "_/" + self.repo.as_posix().lstrip("/")
        self.label = f"{self.repo_name}/a1"
        self.worktree = home / ".worktrees" / self.repo_folder / "a1"
        gitconfig = self.root / "gitconfig"
        gitconfig.touch()

        self.env = {
            **{
                name: value
                for name, value in os.environ.items()
                if not name.startswith(("REX_", "WORKTREES_"))
            },
            "PATH": f"{stubs}{os.pathsep}{os.environ['PATH']}",
            "HOME": str(home),
            "XDG_CONFIG_HOME": str(self.root / "config"),
            "GIT_CONFIG_GLOBAL": str(gitconfig),
            "GIT_CONFIG_NOSYSTEM": "1",
            "JJ_USER": "Test User",
            "JJ_EMAIL": "test@example.com",
            "STUB_LOG": str(self.log),
            "REX_STUB_STATE": str(self.state),
            "WORKTREES_FZF_PATH": str(stubs / "fzf"),
            "WORKTREES_LSOF_PATH": str(stubs / "lsof"),
            # As in a Rex terminal, so open acts in Rex without --app.
            "REX_BLOCK": "block:caller",
        }
        self.set_rex(
            sessions=[UNRELATED_SESSION], clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT]
        )

        _ = subprocess.run(
            ["git", "init", "--initial-branch=main", str(self.repo)],
            env=self.env,
            check=True,
            capture_output=True,
        )
        (self.repo / "tracked").touch()
        for command in (
            ["jj", "git", "init", "--colocate"],
            ["jj", "commit", "-m", "initial"],
        ):
            _ = subprocess.run(
                command, cwd=self.repo, env=self.env, check=True, capture_output=True
            )
        # Push main so trunk() is main@origin rather than root().
        remote = self.root / "remote.git"
        _ = subprocess.run(
            ["git", "init", "--bare", str(remote)],
            env=self.env,
            check=True,
            capture_output=True,
        )
        _ = self.jj(self.repo, "git", "remote", "add", "origin", str(remote))
        _ = self.jj(self.repo, "bookmark", "create", "main", "-r", "@-")
        _ = self.jj(self.repo, "git", "push", "--bookmark", "main")

    def set_rex(
        self, *, sessions: list[dict[str, str]], clients: list[dict[str, object]]
    ) -> None:
        _ = self.state.write_text(
            json.dumps({"sessions": sessions, "clients": clients})
        )

    def sessions(self) -> list[dict[str, str]]:
        return cast(
            list[dict[str, str]], json.loads(self.state.read_text())["sessions"]
        )

    def rex_calls(self) -> list[list[str]]:
        if not self.log.exists():
            return []
        return [
            cast(list[str], json.loads(line))
            for line in self.log.read_text().splitlines()
        ]

    def performed(self) -> list[dict[str, object]]:
        return [
            cast(dict[str, object], json.loads(call[3]))
            for call in self.rex_calls()
            if call[:3] == ["api", "call", "client.perform"]
        ]

    def run_cli(
        self, *arguments: str, cwd: Path | None = None, stdin: str = "", **env: str
    ) -> subprocess.CompletedProcess[str]:
        _ = self.log.write_text("")
        return subprocess.run(
            [CLI, *arguments],
            input=stdin,
            cwd=cwd if cwd is not None else self.repo,
            env={**self.env, **env},
            text=True,
            capture_output=True,
            check=False,
            timeout=120,
        )

    def run_ok(
        self, *arguments: str, cwd: Path | None = None, stdin: str = "", **env: str
    ) -> subprocess.CompletedProcess[str]:
        result = self.run_cli(*arguments, cwd=cwd, stdin=stdin, **env)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result

    def jj(self, cwd: Path, *arguments: str) -> str:
        return subprocess.run(
            ["jj", *arguments],
            cwd=cwd,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        ).stdout

    def commit(self, cwd: Path, revision: str) -> str:
        return self.jj(cwd, "log", "--no-graph", "-r", revision, "-T", "commit_id")

    def workspace_names(self) -> list[str]:
        return self.jj(
            self.repo, "workspace", "list", "-T", 'name ++ "\n"'
        ).splitlines()

    def new_worktree(self, name: str = "a1") -> None:
        """Create worktree NAME open in one Rex session.

        The Rex calls that took are then forgotten.
        """
        _ = self.run_ok("new", name)
        _ = self.run_ok("open", name, "--app", "rex")
        _ = self.log.write_text("")

    def ls_json(self) -> list[dict[str, object]]:
        return cast(
            list[dict[str, object]], json.loads(self.run_ok("list", "--json").stdout)
        )

    def registry(self) -> Path:
        return self.root / "config" / "worktrees" / "repositories.json"

    def init_repository(self, path: Path) -> Path:
        """Create a jj repository at PATH, with no worktree."""
        path.mkdir(parents=True)
        _ = subprocess.run(
            ["jj", "git", "init"],
            cwd=path,
            env=self.env,
            check=True,
            capture_output=True,
        )
        return path

    def add_outside_worktree(self, name: str = "side") -> Path:
        """Add a workspace NAME outside ~/.worktrees with plain jj.

        It is added as one made by hand would be.
        """
        folder = self.root / f"elsewhere-{name}"
        _ = self.jj(self.repo, "workspace", "add", "--name", name, str(folder))
        return folder

    def git_worktrees(self) -> str:
        return subprocess.run(
            ["git", "worktree", "list"],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        ).stdout
