"""The shared fixture: worktrees run against real jj repositories.

The rex, herdr-app, hc, fzf, and lsof executables are fakes.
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
        state["sessions"] = [s for s in state["sessions"] if s["session_id"] != session_id]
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
        reply({"performed_by": json.loads(request)["client_id"]})
    case ["api", "call", "session.view", request]:
        session_id = json.loads(request)["session_id"]
        blocks = [{"block_id": f"{session_id}/1"}, {"block_id": f"{session_id}/2"}]
        reply({"windows": [{"label": "Window 1", "layers": [{"blocks": blocks}]}]})
    case _:
        print(f"fake rex: unexpected {arguments}", file=sys.stderr)
        sys.exit(2)

with open(state_path, "w") as file:
    json.dump(state, file)
"""

# A fake herdr-app keeping the Herdr window's spaces in the JSON file
# $HERDR_STUB_STATE and logging each call's arguments as a JSON array line in
# $HERDR_STUB_LOG. A new space gets one tab named 1 holding one terminal; like
# the running window, space.new accepts only name and folder. With
# $HERDR_STUB_NO_WINDOW set, every call fails as when no Herdr window is open;
# with $HERDR_STUB_BROKEN set, every call fails otherwise; with
# $HERDR_STUB_FAIL_RENAME set, renaming a space fails.
FAKE_HERDR_APP = """\
import json, os, sys

arguments = sys.argv[1:]
with open(os.environ["HERDR_STUB_LOG"], "a") as log:
    log.write(json.dumps(arguments) + "\\n")
if os.environ.get("HERDR_STUB_NO_WINDOW"):
    print("herdr-app: no Herdr window at /app/herdr-app.sock: No such file or directory (os error 2)", file=sys.stderr)
    sys.exit(2)
if os.environ.get("HERDR_STUB_BROKEN"):
    print(json.dumps({"error": "the window did not answer"}))
    sys.exit(1)
state_path = os.environ["HERDR_STUB_STATE"]
with open(state_path) as file:
    state = json.load(file)

def reply(value):
    print(json.dumps(value))

def fail(message):
    print(json.dumps({"error": message}))
    sys.exit(1)

match arguments:
    case ["ls"]:
        reply({"spaces": state["spaces"]})
    case ["do", "space.new", request]:
        request = json.loads(request)
        if set(request) - {"name", "folder"}:
            fail(f"space.new: unknown argument(s): {sorted(set(request) - {'name', 'folder'})}")
        number = len(state["spaces"])
        space_id = f"spcnew{number}"
        terminal = {"terminal": f"tnew{number}", "pane": f"pnew{number}"}
        tab = {"id": f"tbnew{number}", "name": "1", "terminals": [terminal]}
        state["spaces"].append(
            {"id": space_id, "name": request["name"], "folder": request["folder"], "machine": None, "tabs": [tab]}
        )
        reply({"space": space_id, "tab": tab["id"], "terminal": terminal["terminal"]})
    case ["do", "space.select", request]:
        reply({"ok": True})
    case ["do", "space.close", request]:
        request = json.loads(request)
        if request.get("confirmed") is not True:
            fail("space.close asks first unless confirmed")
        state["spaces"] = [space for space in state["spaces"] if space["id"] != request["id"]]
        reply({"ok": True})
    case ["do", "space.rename", request]:
        request = json.loads(request)
        if os.environ.get("HERDR_STUB_FAIL_RENAME"):
            fail("the space is busy")
        if not request.get("id") or not request.get("name"):
            fail("space.rename without an id or name asks the person")
        for space in state["spaces"]:
            if space["id"] == request["id"]:
                space["name"] = request["name"]
        reply({"ok": True})
    case _:
        print(f"fake herdr-app: unexpected {arguments}", file=sys.stderr)
        sys.exit(2)

with open(state_path, "w") as file:
    json.dump(state, file)
"""

# A fake hc whose get reports the Herdr space of each terminal $HERDR_STUB_STATE
# maps under "terminals", as its herdr.space label, or no labels for a terminal
# mapped to null; it fails, as hc does, for any other terminal.
FAKE_HC = """\
import json, os, sys

with open(os.environ["HERDR_STUB_STATE"]) as file:
    terminals = json.load(file)["terminals"]
match sys.argv[1:]:
    case ["get", address, "--json"] if address in terminals:
        space_id = terminals[address]
        print(json.dumps({"address": address, "labels": {} if space_id is None else {"herdr.space": space_id}}))
    case ["get", address, "--json"]:
        print(json.dumps({"error": {"kind": "not_found", "message": f"no terminal {address}"}}), file=sys.stderr)
        sys.exit(1)
    case arguments:
        print(f"fake hc: unexpected {arguments}", file=sys.stderr)
        sys.exit(2)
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


def herdr_space(
    space_id: str, name: str, folder: str, *, machine: str | None = None
) -> dict[str, object]:
    """A Herdr space as herdr-app ls reports it.

    It has two tabs holding three terminals.
    """
    return {
        "id": space_id,
        "name": name,
        "folder": folder,
        "machine": machine,
        "tabs": [
            {
                "id": f"{space_id}-tab1",
                "name": "1",
                "terminals": [{"terminal": f"{space_id}-t1"}],
            },
            {
                "id": f"{space_id}-tab2",
                "name": "fix login",
                "terminals": [
                    {"terminal": f"{space_id}-t2"},
                    {"terminal": f"{space_id}-t3"},
                ],
            },
        ],
    }


UNRELATED_SPACE = herdr_space("spcmine", "dotfiles", "/dotfiles")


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
            ("herdr-app", FAKE_HERDR_APP),
            ("hc", FAKE_HC),
            ("fzf", FAKE_FZF),
            ("lsof", FAKE_LSOF),
        ):
            stub = stubs / name
            _ = stub.write_text(f"#!{sys.executable}\n{script}")
            stub.chmod(0o755)
        self.log = self.root / "stub.log"
        self.state = self.root / "rex-state.json"
        self.herdr_log = self.root / "herdr-stub.log"
        self.herdr_state = self.root / "herdr-state.json"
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
                if not name.startswith(("REX_", "HC_", "HERDR_", "WORKTREES_"))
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
            "HERDR_STUB_LOG": str(self.herdr_log),
            "HERDR_STUB_STATE": str(self.herdr_state),
            "WORKTREES_FZF_PATH": str(stubs / "fzf"),
            "WORKTREES_LSOF_PATH": str(stubs / "lsof"),
            # As in a Rex terminal, so open acts in Rex without --app.
            "REX_BLOCK": "block:caller",
        }
        self.set_rex(
            sessions=[UNRELATED_SESSION], clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT]
        )
        self.set_herdr(spaces=[UNRELATED_SPACE])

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

    def set_herdr(
        self,
        *,
        spaces: list[dict[str, object]],
        terminals: dict[str, str | None] | None = None,
    ) -> None:
        """Set the Herdr window's spaces, and the space hc reports for each terminal.

        A terminal whose space is None has no space label.
        """
        _ = self.herdr_state.write_text(
            json.dumps(
                {
                    "spaces": spaces,
                    "terminals": terminals if terminals is not None else {},
                }
            )
        )

    def herdr_spaces(self) -> list[dict[str, object]]:
        return cast(
            list[dict[str, object]], json.loads(self.herdr_state.read_text())["spaces"]
        )

    def herdr_calls(self) -> list[list[str]]:
        if not self.herdr_log.exists():
            return []
        return [
            cast(list[str], json.loads(line))
            for line in self.herdr_log.read_text().splitlines()
        ]

    def herdr_actions(self) -> list[tuple[str, dict[str, object]]]:
        """Return each herdr-app do call as its command and arguments."""
        return [
            (call[1], cast(dict[str, object], json.loads(call[2])))
            for call in self.herdr_calls()
            if call[0] == "do"
        ]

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
        self, *arguments: str, cwd: Path | None = None, **env: str
    ) -> subprocess.CompletedProcess[str]:
        _ = self.log.write_text("")
        _ = self.herdr_log.write_text("")
        return subprocess.run(
            [CLI, *arguments],
            cwd=cwd if cwd is not None else self.repo,
            env={**self.env, **env},
            text=True,
            capture_output=True,
            check=False,
            timeout=120,
        )

    def run_ok(
        self, *arguments: str, cwd: Path | None = None, **env: str
    ) -> subprocess.CompletedProcess[str]:
        result = self.run_cli(*arguments, cwd=cwd, **env)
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

    # Herdr

    def new_herdr_worktree(self, name: str = "a1") -> str:
        """Create worktree NAME open in one Herdr space and no Rex session.

        Returns the space's ID.
        """
        _ = self.run_ok("new", name)
        _ = self.run_ok("open", name, "--app", "herdr", REX_BLOCK="")
        return str(self.herdr_spaces()[-1]["id"])

    def git_worktrees(self) -> str:
        return subprocess.run(
            ["git", "worktree", "list"],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        ).stdout
