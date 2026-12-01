"""worktrees against real jj repositories, with fake rex, herdr-app, hc, fzf, and lsof executables."""

from __future__ import annotations

import fcntl
import json
import os
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from collections.abc import Callable
from pathlib import Path
from typing import cast, final, override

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
    """A Herdr space as herdr-app ls reports it, with two tabs holding three terminals."""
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


@final
class WorktreesTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        # Resolved, so paths the CLI resolves compare equal on macOS's /var -> /private/var.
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
        # Labels start with the name new registers the repository under, its folder name.
        self.repo_name = "repo"
        # jjx puts the worktrees of a repository outside the home directory under ~/.worktrees/_.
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
        """Set the Herdr window's spaces, and the space hc reports for each terminal (None: no space label)."""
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
        """Create worktree NAME open in one Rex session, then forget the Rex calls that took."""
        _ = self.run_ok("new", name)
        _ = self.run_ok("open", name, "--app", "rex")
        _ = self.log.write_text("")

    def ls_json(self) -> list[dict[str, object]]:
        return cast(
            list[dict[str, object]], json.loads(self.run_ok("list", "--json").stdout)
        )

    # help

    def test_every_command_prints_help(self) -> None:
        # argparse formats a command's help only when asked, so a help string
        # it cannot format fails here rather than for a user.
        for command in (
            ("new",),
            ("open",),
            ("rename",),
            ("list",),
            ("reset",),
            ("close",),
            ("remove",),
            ("repo",),
            ("repo", "add"),
            ("repo", "rename"),
            ("repo", "remove"),
            ("repo", "list"),
            ("repo", "migrate"),
        ):
            with self.subTest(command=command):
                self.assertIn(
                    "usage: worktrees", self.run_ok(*command, "--help").stdout
                )

    def test_help_names_the_apps_it_looks_in(self) -> None:
        # argparse wraps help to the terminal width.
        help_text = " ".join(self.run_ok("--help").stdout.split())

        self.assertIn(
            "Reusable jj worktrees, opened in Rex sessions and Herdr spaces.", help_text
        )
        self.assertIn(
            "show a worktree in Rex or Herdr, creating its Rex session or Herdr space there if needed",
            help_text,
        )
        self.assertIn("its Rex sessions and Herdr spaces stay", help_text)
        self.assertIn(
            "close every Rex session and Herdr space a worktree is open in;", help_text
        )
        self.assertIn(
            "refuses while it is open in Rex or Herdr, programs run in it, or it has unsaved work",
            help_text,
        )
        self.assertIn(
            "Only the worktrees of registered repositories are managed", help_text
        )
        self.assertIn(
            "A worktree's label is REPO/NAME, REPO being its repository's registered name.",
            help_text,
        )
        self.assertIn(
            "The registry is $XDG_CONFIG_HOME/worktrees/repositories.json (~/.config when unset), "
            + 'shaped {"repositories": {"REPO": {"path": "~/main/checkout"}}}',
            help_text,
        )

    def test_repo_help_describes_names_and_migrate(self) -> None:
        def help_of(*command: str) -> str:
            # Wide, so argparse breaks no line inside a hyphenated word.
            return " ".join(
                self.run_ok(*command, "--help", COLUMNS="1000").stdout.split()
            )

        add = help_of("repo", "add")
        migrate = help_of("repo", "migrate")

        self.assertIn("--name NAME the name to register it under", add)
        self.assertIn("(default: its main checkout's folder name)", add)
        self.assertIn(
            "When NAME is registered for a folder that no longer exists, that entry moves to this repository",
            add,
        )
        self.assertIn(
            "convert the old registry to repositories.json, and relabel sessions and spaces",
            help_of("repo"),
        )
        self.assertIn(
            "each named after its folder, or <parent folder>-<folder> when an earlier one took that name",
            migrate,
        )
        self.assertIn("is relabelled to its label, such as x/fix, in place", migrate)
        self.assertIn(
            "--dry-run say what migrate would register and relabel, and do nothing",
            migrate,
        )
        self.assertIn("--names print only the names", help_of("repo", "list"))

    def test_command_help_names_each_apps_own_noun(self) -> None:
        def help_of(*command: str) -> str:
            return " ".join(self.run_ok(*command, "--help").stdout.split())

        self.assertIn(
            "close only APP's sessions or spaces; repeat for several (default: every app; rex, herdr)",
            help_of("close"),
        )
        self.assertIn("(default: the app this runs in; rex, herdr)", help_of("open"))
        self.assertIn(
            'lists an {"app", "id"} object per Rex session or Herdr space it is open in',
            help_of("list"),
        )
        self.assertIn(
            "its worktrees and their Rex sessions and Herdr spaces stay, unmanaged",
            help_of("repo"),
        )

    # new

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

    # open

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

    def test_new_outside_a_repository_asks_to_run_it_inside_one(self) -> None:
        result = self.run_cli("new", "a1", cwd=self.root)

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "run worktrees new inside the repository the worktree belongs to",
            result.stderr,
        )
        self.assertNotIn("REPO/NAME", result.stderr)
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

    # list

    def test_list_reports_free_and_busy_worktrees_and_leaves_other_sessions_out(
        self,
    ) -> None:
        self.new_worktree()
        self.new_worktree("a2")
        _ = (self.worktree.parent / "a2" / "edited").write_text("change\n")
        _ = self.jj(self.worktree.parent / "a2", "describe", "-m", "fix the login")

        rows = self.ls_json()

        self.assertEqual(
            [(row["label"], row["state"], row["task"], row["open"]) for row in rows],
            [
                (self.label, "free", "", [{"app": "rex", "id": "session:new1"}]),
                (
                    f"{self.repo_name}/a2",
                    "busy",
                    "fix the login",
                    [{"app": "rex", "id": "session:new2"}],
                ),
            ],
        )

    def test_list_names_a_worktrees_bookmark_as_its_task(self) -> None:
        self.new_worktree()
        _ = self.jj(self.worktree, "describe", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@")

        self.assertEqual(self.ls_json()[0]["task"], "login-fix")

    def test_list_names_lists_worktree_arguments_without_reading_state_or_rex(
        self,
    ) -> None:
        self.new_worktree()

        inside = self.run_ok("list", "--names").stdout.splitlines()
        outside = self.run_ok("list", "--names", cwd=self.root).stdout.splitlines()

        self.assertEqual(inside, ["a1", self.label])
        self.assertEqual(outside, [self.label])
        self.assertEqual(self.rex_calls(), [])

    def test_list_table_lists_worktrees(self) -> None:
        self.new_worktree()

        lines = self.run_ok("list").stdout.splitlines()

        self.assertEqual(lines[0].split(), ["WORKTREE", "STATE", "OPEN", "TASK"])
        self.assertEqual(lines[1].split(), [self.label, "free", "Rex"])

    def test_list_counts_every_session_of_a_worktree(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])
        _ = self.run_ok("new", "never-opened")

        lines = self.run_ok("list").stdout.splitlines()
        rows = self.ls_json()

        self.assertEqual(lines[1].split(), [self.label, "free", "Rex", "(2)"])
        self.assertEqual(lines[2].split()[2], "-")
        self.assertEqual(len(cast(list[object], rows[0]["open"])), 2)
        self.assertEqual(rows[1]["open"], [])

    # reset

    def test_reset_refuses_uncommitted_edits_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn("(no description)", result.stderr)
        self.assertIn(f"then run again: worktrees reset {self.label}", result.stderr)
        self.assertTrue((self.worktree / "edited").exists())

    def test_reset_refuses_a_described_empty_change(self) -> None:
        self.new_worktree()
        _ = self.jj(self.worktree, "describe", "-m", "plan the fix")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("plan the fix (empty)", result.stderr)

    def test_reset_refuses_committed_work_without_a_bookmark(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        committed = self.commit(self.worktree, "@-")

        result = self.run_cli("reset", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn("fix the login", result.stderr)
        self.assertEqual(self.commit(self.worktree, "@-"), committed)
        self.assertEqual(self.ls_json()[0]["state"], "busy")

    def test_reset_moves_bookmarked_work_off_the_worktree_and_keeps_the_session(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@-")
        kept = self.commit(self.worktree, "login-fix")

        _ = self.run_ok("reset", "a1")

        self.assertEqual(
            self.commit(self.worktree, "@-"), self.commit(self.repo, "trunk()")
        )
        self.assertEqual(self.commit(self.repo, "login-fix"), kept)
        self.assertFalse((self.worktree / "edited").exists())
        self.assertEqual(self.ls_json()[0]["state"], "free")
        self.assertEqual(len(self.sessions()), 2)
        self.assertNotIn("kill", [call[0] for call in self.rex_calls()])

    def test_reset_dry_run_changes_nothing(self) -> None:
        self.new_worktree()
        working_copy = self.commit(self.worktree, "@")

        result = self.run_ok("reset", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertEqual(self.commit(self.worktree, "@"), working_copy)

    # close

    def test_close_closes_only_the_worktrees_session_and_keeps_its_work(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_ok("close", "a1")

        self.assertIn(
            f"Close Rex session {self.label}: 1 tab (Window 1), 2 panes", result.stdout
        )
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])
        self.assertTrue((self.worktree / "edited").exists())

    def test_close_dry_run_changes_nothing(self) -> None:
        self.new_worktree()

        result = self.run_ok("close", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertEqual(len(self.sessions()), 2)

    def test_close_without_a_session_reports_it_and_succeeds(self) -> None:
        self.new_worktree()
        self.set_rex(sessions=[UNRELATED_SESSION], clients=[LOCAL_APP])

        result = self.run_ok("close", "a1")

        self.assertIn("nothing to close", result.stderr)
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])

    def test_close_closes_every_session_of_the_worktree(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        result = self.run_ok("close", "a1")

        self.assertEqual(result.stdout.count(f"Close Rex session {self.label}"), 2)
        self.assertEqual(self.sessions(), [UNRELATED_SESSION])

    def test_close_closes_the_session_it_runs_in_last(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        _ = self.run_ok("close", "a1", REX_BLOCK="session:new1/2")

        kills = [call[1] for call in self.rex_calls() if call[0] == "kill"]
        self.assertEqual(kills, ["session:dup", "session:new1"])

    def test_reset_close_and_remove_without_a_worktree_pick_one_with_fzf(self) -> None:
        self.new_worktree()

        _ = self.run_ok("reset", "--dry-run", FAKE_FZF_PICK=self.label)
        closed = self.run_ok("close", FAKE_FZF_PICK=self.label)
        removed = self.run_ok("remove", FAKE_FZF_PICK=self.label)

        self.assertIn(f"Close Rex session {self.label}", closed.stdout)
        self.assertIn(f"Remove {self.label}", removed.stdout)
        self.assertFalse(self.worktree.exists())

    def test_picker_lists_the_worktree_it_runs_in_first(self) -> None:
        self.new_worktree()
        self.new_worktree("a2")
        inside_a2 = self.worktree.parent / "a2" / "sub"
        inside_a2.mkdir()

        # An empty pick takes fzf's first line, where its cursor starts.
        result = self.run_ok("close", "--dry-run", cwd=inside_a2, FAKE_FZF_PICK="")

        self.assertIn(f"Close Rex session {self.repo_name}/a2", result.stdout)
        self.assertNotIn(self.label, result.stdout)

    def test_reset_close_and_remove_picker_closed_without_a_pick_does_nothing(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        for command in ("reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_ok(command, FAKE_FZF_PICK="no such worktree")
                self.assertEqual((result.stdout, result.stderr), ("", ""))
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue((self.worktree / "edited").exists())

    def test_commands_without_a_worktree_or_fzf_show_their_help(self) -> None:
        self.new_worktree()

        for command in ("open", "reset", "close", "remove"):
            with self.subTest(command=command):
                result = self.run_cli(
                    command, WORKTREES_FZF_PATH=str(self.root / "missing-fzf")
                )
                self.assertEqual(result.returncode, 2)
                self.assertIn("give a WORKTREE instead", result.stderr)
                self.assertIn(f"usage: worktrees {command}", result.stderr)
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())

    # remove

    def close_session(self) -> None:
        _ = self.run_ok("close", "a1")

    def test_remove_deletes_a_closed_worktree_and_keeps_its_bookmarked_work(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        _ = self.jj(self.worktree, "bookmark", "create", "login-fix", "-r", "@-")
        kept = self.commit(self.worktree, "login-fix")
        self.close_session()

        result = self.run_ok("remove", "a1")

        self.assertIn(f"Remove {self.label}: delete its folder", result.stdout)
        self.assertFalse(self.worktree.exists())
        self.assertEqual(self.commit(self.repo, "login-fix"), kept)
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertEqual(self.ls_json(), [])

    def test_remove_refuses_an_open_session_naming_close(self) -> None:
        self.new_worktree()

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(f"refusing to remove {self.label}", result.stderr)
        self.assertIn(
            f"it is open in 1 Rex session; close it with: worktrees close {self.label}",
            result.stderr,
        )
        self.assertNotIn("not under a bookmark", result.stderr)
        self.assertTrue(self.worktree.exists())

    def test_remove_counts_every_open_session(self) -> None:
        self.new_worktree()
        duplicate = {"session_id": "session:dup", "label": self.label}
        self.set_rex(sessions=[*self.sessions(), duplicate], clients=[LOCAL_APP])

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"it is open in 2 Rex sessions; close them with: worktrees close {self.label}",
            result.stderr,
        )
        self.assertTrue(self.worktree.exists())

    def test_remove_refuses_while_programs_run_in_the_worktree(self) -> None:
        self.new_worktree()
        self.close_session()
        (self.worktree / "web").mkdir()
        running = f"p777\nR1\ncnode\nn{self.worktree}/web\np778\nR1\ncfish\nn{self.worktree}\n"

        for arguments in (["remove", "a1"], ["remove", "a1", "--dry-run"]):
            with self.subTest(arguments=arguments):
                result = self.run_cli(*arguments, FAKE_LSOF_OUTPUT=running)

                self.assertEqual(result.returncode, 1)
                self.assertIn(f"refusing to remove {self.label}", result.stderr)
                self.assertIn("2 programs are running in its folder:", result.stderr)
                self.assertIn(f"777  node  {self.worktree}/web", result.stderr)
                self.assertIn(f"778  fish  {self.worktree}", result.stderr)
                self.assertIn("stop any left with: kill 777 778", result.stderr)
                self.assertTrue(self.worktree.exists())

    def test_remove_ignores_programs_in_a_folder_that_only_shares_its_name_prefix(
        self,
    ) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok(
            "remove", "a1", FAKE_LSOF_OUTPUT=f"p777\nR1\ncnode\nn{self.worktree}0\n"
        )

        self.assertIn(f"Remove {self.label}", result.stdout)
        self.assertFalse(self.worktree.exists())

    def test_remove_ignores_the_shell_that_runs_it(self) -> None:
        self.new_worktree()
        self.close_session()
        # The command itself and the shell that started it, both inside the worktree.
        callers = f"p{{caller}}\nR4242\ncpython3\nn{self.worktree}\np4242\nR1\ncfish\nn{self.worktree}\n"

        result = self.run_ok(
            "remove", "a1", cwd=self.worktree, FAKE_LSOF_OUTPUT=callers
        )

        self.assertIn(f"Remove {self.label}", result.stdout)
        self.assertFalse(self.worktree.exists())

    def test_remove_deletes_nothing_when_programs_cannot_be_listed(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_cli("remove", "a1", FAKE_LSOF_FAIL="1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "could not list running programs with lsof: lsof: cannot list processes",
            result.stderr,
        )
        self.assertTrue(self.worktree.exists())

    def test_remove_refuses_unsaved_work_naming_the_commands_that_save_or_drop_it(
        self,
    ) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        _ = self.jj(self.worktree, "commit", "-m", "fix the login")
        committed = self.jj(
            self.worktree,
            "log",
            "--no-graph",
            "-r",
            "@-",
            "-T",
            "change_id.shortest(8)",
        )
        self.close_session()

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("fix the login", result.stderr)
        self.assertIn(
            f"jj -R {self.worktree} bookmark create NAME -r {committed}", result.stderr
        )
        self.assertIn(f"jj -R {self.worktree} abandon {committed}", result.stderr)
        self.assertNotIn("close it with", result.stderr)
        self.assertTrue((self.worktree / "edited").exists())

    def test_remove_advice_works_when_other_workspaces_working_copies_are_immutable(
        self,
    ) -> None:
        config = self.root / "config" / "jj" / "config.toml"
        config.parent.mkdir(parents=True)
        _ = config.write_text(
            "[revset-aliases]\n"
            + '"immutable_heads()" = "builtin_immutable_heads() | (working_copies() ~ @ ~ (builtin_immutable_heads()..@)::)"\n'
        )
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")
        self.close_session()

        refusal = self.run_cli("remove", "a1").stderr
        drop = next(line for line in refusal.splitlines() if "drop it:" in line).split(
            "drop it:", 1
        )[1]
        _ = subprocess.run(
            shlex.split(drop),
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
        )

        _ = self.run_ok("remove", "a1")
        self.assertFalse(self.worktree.exists())

    def test_remove_reports_every_reason_at_once(self) -> None:
        self.new_worktree()
        _ = (self.worktree / "edited").write_text("change\n")

        result = self.run_cli("remove", "a1")

        self.assertEqual(result.returncode, 1)
        self.assertIn("close it with", result.stderr)
        self.assertIn("not under a bookmark", result.stderr)
        self.assertIn(f"then run again: worktrees remove {self.label}", result.stderr)

    def test_remove_dry_run_changes_nothing(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok("remove", "a1", "--dry-run")

        self.assertIn("Dry run; nothing changed.", result.stdout)
        self.assertTrue(self.worktree.exists())
        self.assertIn("a1", self.workspace_names())

    def test_remove_from_inside_the_worktree_says_to_leave_it(self) -> None:
        self.new_worktree()
        self.close_session()

        result = self.run_ok("remove", "a1", cwd=self.worktree)

        self.assertFalse(self.worktree.exists())
        self.assertIn("cd elsewhere", result.stderr)

    # repositories

    def registry(self) -> Path:
        return self.root / "config" / "worktrees" / "repositories.json"

    def old_registry(self) -> Path:
        return self.root / "config" / "worktrees" / "repositories"

    def write_registry(self, text: str) -> None:
        self.registry().parent.mkdir(parents=True, exist_ok=True)
        _ = self.registry().write_text(text)

    def registry_entries(self) -> dict[str, dict[str, object]]:
        return cast(
            dict[str, dict[str, object]],
            json.loads(self.registry().read_text())["repositories"],
        )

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

    def repo_list(self, cwd: Path | None = None) -> list[str]:
        return self.run_ok("repo", "list", cwd=cwd).stdout.splitlines()

    def add_outside_worktree(self, name: str = "side") -> Path:
        """Add a workspace NAME outside ~/.worktrees with plain jj, as one made by hand would be."""
        folder = self.root / f"elsewhere-{name}"
        _ = self.jj(self.repo, "workspace", "add", "--name", name, str(folder))
        return folder

    def test_new_registers_its_repository_once(self) -> None:
        first = self.run_ok("new", "a1")
        second = self.run_ok("new", "a2")

        self.assertIn(
            f"Registered {self.repo} as repo, so its worktrees are managed",
            first.stderr,
        )
        self.assertNotIn("Registered", second.stderr)
        self.assertEqual(self.repo_list(), [f"repo  {self.repo}"])

    def test_new_refuses_a_name_an_outside_worktree_or_the_main_checkout_has(
        self,
    ) -> None:
        _ = self.add_outside_worktree()

        taken = self.run_cli("new", "side")
        main = self.run_cli("new", "default")

        self.assertEqual(taken.returncode, 1)
        self.assertIn(
            f"{self.repo_name}/side already exists; open it with: worktrees open {self.repo_name}/side",
            taken.stderr,
        )
        self.assertEqual(main.returncode, 1)
        self.assertIn(
            "default names this repository's main checkout; choose another name",
            main.stderr,
        )

    def test_repo_add_from_a_worktree_registers_its_main_checkout_once(self) -> None:
        _ = self.run_ok("new", "a1")
        self.registry().unlink()
        inside = self.worktree / "sub"
        inside.mkdir()

        added = self.run_ok("repo", "add", cwd=inside)
        again = self.run_ok("repo", "add", str(self.repo), cwd=self.root)

        self.assertEqual(
            added.stdout,
            f"Registered {self.repo} as repo, so its worktrees are managed\n",
        )
        self.assertEqual(again.stdout, f"{self.repo} is already registered as repo\n")
        self.assertEqual(self.repo_list(cwd=self.root), [f"repo  {self.repo}"])

    def test_repo_add_outside_a_repository_says_how_to_name_one(self) -> None:
        result = self.run_cli("repo", "add", cwd=self.root)

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "is not in a jj repository; run worktrees repo add inside the repository, or give its path",
            result.stderr,
        )
        self.assertFalse(self.registry().exists())

    def test_registry_names_repositories_and_spells_home_with_a_tilde(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")

        _ = self.run_ok("repo", "add", cwd=home_repo)
        _ = self.run_ok("repo", "add", "--name", "mine")

        self.assertEqual(
            self.registry().read_text(),
            '{\n  "repositories": {\n    "proj": {\n      "path": "~/proj"\n    },\n'
            + f'    "mine": {{\n      "path": "{self.repo}"\n    }}\n  }}\n}}\n',
        )
        self.assertEqual(self.repo_list(), [f"proj  {home_repo}", f"mine  {self.repo}"])
        self.assertEqual(self.run_ok("repo", "list", "--names").stdout, "proj\nmine\n")
        _ = self.run_ok("repo", "remove", "~/proj")
        self.assertEqual(list(self.registry_entries()), ["mine"])

    def test_registry_keeps_order_and_unknown_keys_and_fields(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")
        self.write_registry(
            '{"zeta": 1, "repositories": {"proj": {"color": "red", "path": "~/proj"}}, "alpha": [true]}'
        )

        _ = self.run_ok("repo", "add")
        _ = self.run_ok("repo", "remove", "proj", cwd=home_repo)
        _ = self.run_ok("repo", "add", cwd=home_repo)

        self.assertEqual(
            json.loads(self.registry().read_text()),
            {
                "zeta": 1,
                "repositories": {
                    "repo": {"path": str(self.repo)},
                    "proj": {"path": "~/proj"},
                },
                "alpha": [True],
            },
        )
        self.assertEqual(
            list(json.loads(self.registry().read_text())),
            ["zeta", "repositories", "alpha"],
        )
        self.write_registry(
            '{"repositories": {"proj": {"color": "red", "path": "~/proj"}}}'
        )
        _ = self.run_ok("repo", "add")
        self.assertEqual(
            self.registry_entries(),
            {
                "proj": {"color": "red", "path": "~/proj"},
                "repo": {"path": str(self.repo)},
            },
        )

    def test_registry_written_through_a_symlink_keeps_it_and_locks_beside_its_target(
        self,
    ) -> None:
        target = self.root / "managed" / "repositories.json"
        target.parent.mkdir()
        _ = target.write_text("{}\n")
        self.registry().parent.mkdir(parents=True)
        self.registry().symlink_to(target)

        _ = self.run_ok("repo", "add")

        self.assertTrue(self.registry().is_symlink())
        self.assertEqual(
            json.loads(target.read_text()),
            {"repositories": {"repo": {"path": str(self.repo)}}},
        )
        self.assertTrue((target.parent / "repositories.json.lock").exists())
        self.assertFalse((self.registry().parent / "repositories.json.lock").exists())

    def test_repo_add_waits_for_the_registry_lock_and_keeps_the_entry_added_meanwhile(
        self,
    ) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")
        _ = self.run_ok("repo", "add", cwd=home_repo)
        before = self.registry().read_text()

        with (self.registry().parent / "repositories.json.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            waiting = subprocess.Popen(
                [CLI, "repo", "add"],
                cwd=self.repo,
                env=self.env,
                text=True,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            self.addCleanup(waiting.wait)
            self.addCleanup(waiting.kill)
            # Unlocked, repo add finishes well within this; a slow start only makes the check weaker, never fail.
            with self.assertRaises(
                subprocess.TimeoutExpired,
                msg="repo add finished while the registry was locked",
            ):
                _ = waiting.wait(timeout=3)
            self.assertEqual(self.registry().read_text(), before)
            # Another edit lands while repo add waits; repo add must read the registry only once it holds the lock.
            document = json.loads(before)
            document["repositories"]["other"] = {"path": "~/other"}
            self.write_registry(json.dumps(document))
        stdout, stderr = waiting.communicate(timeout=120)

        self.assertEqual(waiting.returncode, 0, stderr)
        self.assertEqual(
            stdout, f"Registered {self.repo} as repo, so its worktrees are managed\n"
        )
        self.assertEqual(
            self.registry_entries(),
            {
                "proj": {"path": "~/proj"},
                "other": {"path": "~/other"},
                "repo": {"path": str(self.repo)},
            },
        )

    def test_a_registry_breaking_its_rules_fails_every_command(self) -> None:
        link = self.root / "link"
        link.symlink_to(self.repo)
        cases = [
            (
                "{",
                "it is not valid JSON: Expecting property name enclosed in double quotes",
            ),
            ("[]", "it must hold a JSON object"),
            ('{"repositories": []}', '"repositories" must be an object'),
            (
                '{"repositories": {"r": "~/r"}}',
                "repository 'r' must be an object with a string \"path\"",
            ),
            (
                '{"repositories": {"r": {"path": 1}}}',
                "repository 'r' must be an object with a string \"path\"",
            ),
            (
                '{"repositories": {"-r": {"path": "~/r"}}}',
                "repository name '-r' must be one path component",
            ),
            (
                '{"repositories": {"a/b": {"path": "~/r"}}}',
                "repository name 'a/b' must be one path component",
            ),
            (
                '{"repositories": {"r": {"path": "~/x"}, "r": {"path": "~/y"}}}',
                "key 'r' appears more than once",
            ),
            (
                '{"repositories": {"r": {"path": "~/x", "path": "~/y"}}}',
                "key 'path' appears more than once",
            ),
            (
                json.dumps(
                    {
                        "repositories": {
                            "a": {"path": str(self.repo)},
                            "b": {"path": str(link)},
                        }
                    }
                ),
                f"repositories 'a' and 'b' name the same folder, {self.repo}",
            ),
        ]
        for text, problem in cases:
            with self.subTest(text=text):
                self.write_registry(text)

                listed = self.run_cli("list")
                added = self.run_cli("repo", "add")

                for result in (listed, added):
                    self.assertEqual(result.returncode, 1, result.stdout)
                    self.assertIn(
                        f"the registry {self.registry()} is invalid: {problem}",
                        result.stderr,
                    )
                self.assertEqual(self.registry().read_text(), text)

    def test_only_an_old_registry_refuses_every_command_but_migrate(self) -> None:
        self.old_registry().parent.mkdir(parents=True)
        _ = self.old_registry().write_text(f"{self.repo}\n")
        message = (
            f"the registry {self.old_registry()} is in the old format; preview the change with: "
            + "worktrees repo migrate --dry-run; then run: worktrees repo migrate"
        )

        results = [
            self.run_cli(*command)
            for command in (["list"], ["new", "a1"], ["repo", "add"], ["repo", "list"])
        ]

        for result in results:
            self.assertEqual(result.returncode, 1, result.stdout)
            self.assertIn(message, result.stderr)
        self.assertEqual(
            sorted(path.name for path in self.old_registry().parent.iterdir()),
            ["repositories"],
        )
        self.assertEqual(self.old_registry().read_text(), f"{self.repo}\n")
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertEqual(self.rex_calls(), [])
        _ = self.run_ok("list", "--help")

    def test_labels_use_the_repository_name_and_folders_keep_their_paths(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "projects" / "x")

        _ = self.run_ok("repo", "add", cwd=home_repo)
        created = self.run_ok("new", "a1", cwd=home_repo)
        _ = self.run_ok("open", "a1", cwd=home_repo)

        folder = self.root / "home" / ".worktrees" / "projects" / "x" / "a1"
        self.assertEqual(created.stdout, f"{folder}\n")
        self.assertEqual(
            [(row["label"], row["path"]) for row in self.ls_json()],
            [("x/a1", str(folder))],
        )
        self.assertEqual(self.sessions()[-1]["label"], "x/a1")
        self.assertEqual(
            self.run_ok("list", "--names", cwd=home_repo).stdout, "a1\nx/a1\n"
        )

    def test_repo_add_names_a_repository_and_keeps_an_existing_name(self) -> None:
        added = self.run_ok("repo", "add", "--name", "mine")
        same = self.run_ok("repo", "add", "--name", "mine")
        bare = self.run_ok("repo", "add")
        other = self.run_cli("repo", "add", "--name", "theirs")

        self.assertEqual(
            added.stdout,
            f"Registered {self.repo} as mine, so its worktrees are managed\n",
        )
        for result in (same, bare):
            self.assertEqual(
                result.stdout, f"{self.repo} is already registered as mine\n"
            )
        self.assertEqual(other.returncode, 1)
        self.assertIn(
            f"{self.repo} is already registered as mine; rename it with: worktrees repo rename mine theirs",
            other.stderr,
        )
        self.assertEqual(self.registry_entries(), {"mine": {"path": str(self.repo)}})
        _ = self.run_ok("new", "a1")
        self.assertEqual([row["label"] for row in self.ls_json()], ["mine/a1"])

    def test_repo_add_refuses_a_name_breaking_the_name_rule(self) -> None:
        for name in ("-x", "a/b", ".."):
            with self.subTest(name=name):
                result = self.run_cli("repo", "add", f"--name={name}")

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(
                    f"repository name {name!r} must be one path component that does not start with -",
                    result.stderr,
                )
        self.assertFalse(self.registry().exists())

    def test_repo_add_moves_a_name_whose_folder_is_gone(self) -> None:
        gone = self.root / "gone"
        self.write_registry(
            json.dumps(
                {
                    "repositories": {
                        "repo": {"path": str(gone), "color": "red"},
                        "last": {"path": "~/last"},
                    }
                }
            )
        )
        _ = self.add_outside_worktree()

        result = self.run_ok("repo", "add")

        self.assertEqual(result.stdout, f"Moved repo from {gone} to {self.repo}\n")
        self.assertEqual(
            self.registry_entries(),
            {
                "repo": {"path": str(self.repo), "color": "red"},
                "last": {"path": "~/last"},
            },
        )
        self.assertEqual(list(self.registry_entries()), ["repo", "last"])
        self.assertEqual([row["label"] for row in self.ls_json()], ["repo/side"])

    def test_repo_add_and_new_refuse_a_name_another_repository_has(self) -> None:
        someone = self.init_repository(self.root / "someone" / "repo")
        _ = self.run_ok("repo", "add", cwd=someone)
        registry = self.registry().read_text()

        added = self.run_cli("repo", "add")
        added_by_path = self.run_cli("repo", "add", str(self.repo), cwd=self.root)
        created = self.run_cli("new", "a1")

        suggested = f"worktrees repo add --name {self.root.name}-repo"
        self.assertEqual(added.returncode, 1)
        self.assertIn(
            f"repo already names the repository {someone}; register this one under another name with: {suggested}\n",
            added.stderr,
        )
        self.assertIn(f"with: {suggested} {self.repo}\n", added_by_path.stderr)
        self.assertEqual(created.returncode, 1)
        self.assertIn(
            f"with: {suggested}; then run: worktrees new a1\n", created.stderr
        )
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertFalse((self.root / "home" / ".worktrees").exists())

        _ = self.run_ok("repo", "add", "--name", f"{self.root.name}-repo")
        _ = self.run_ok("new", "a1")
        self.assertEqual(
            [row["label"] for row in self.ls_json()], [f"{self.root.name}-repo/a1"]
        )

    def test_repo_add_refuses_a_name_too_long_for_an_existing_worktrees_label(
        self,
    ) -> None:
        _ = self.add_outside_worktree("w")
        fits = "n" * 126  # n.../w is 128 bytes
        too_long = "n" * 127

        refused = self.run_cli("repo", "add", "--name", too_long)
        added = self.run_ok("repo", "add", "--name", fits)

        self.assertEqual(refused.returncode, 1, refused.stdout)
        self.assertIn(
            f"{too_long}/w is 129 bytes; Rex session labels hold at most 128; "
            + "register the repository under a shorter name with: worktrees repo add --name NAME",
            refused.stderr,
        )
        self.assertIn(f"as {fits}", added.stdout)
        self.assertEqual(list(self.registry_entries()), [fits])

    def test_list_shows_worktrees_outside_the_worktrees_folder_but_not_the_main_checkout(
        self,
    ) -> None:
        _ = self.run_ok("repo", "add")
        folder = self.add_outside_worktree()

        rows = self.ls_json()

        self.assertEqual(
            [(row["label"], row["path"]) for row in rows],
            [(f"{self.repo_name}/side", str(folder))],
        )

    def test_open_close_and_remove_act_on_a_worktree_outside_the_worktrees_folder(
        self,
    ) -> None:
        _ = self.run_ok("repo", "add")
        folder = self.add_outside_worktree()

        opened = self.run_ok("open", "side")
        self.assertEqual(opened.stdout, f"{folder}\n")
        self.assertIn(
            ["new", f"{self.repo_name}/side", "--cwd", str(folder), "--json"],
            self.rex_calls(),
        )
        _ = self.run_ok("close", "side")
        _ = self.run_ok("remove", "side")

        self.assertFalse(folder.exists())
        self.assertNotIn("side", self.workspace_names())

    def test_list_leaves_out_a_worktree_whose_folder_is_gone(self) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("new", "a2")
        shutil.rmtree(self.worktree)

        self.assertEqual(
            [row["label"] for row in self.ls_json()], [f"{self.repo_name}/a2"]
        )

    def test_an_unregistered_repository_is_named_wherever_its_worktrees_are_missing(
        self,
    ) -> None:
        _ = self.add_outside_worktree()
        hint = f"{self.repo} is not registered, so its worktrees are not managed; register it with: worktrees repo add"

        listed = self.run_ok("list")
        picked = self.run_cli("open", FAKE_FZF_PICK="side")
        bare = self.run_cli("open", "side")
        bare_rex_calls = self.rex_calls()
        outside = self.run_ok("list", cwd=self.root)

        self.assertEqual(listed.stdout, "")
        self.assertIn(hint, listed.stderr)
        self.assertIn(hint, picked.stderr)
        self.assertEqual(bare.returncode, 1)
        self.assertIn(hint, bare.stderr)
        self.assertEqual(bare_rex_calls, [])
        self.assertNotIn("not registered", outside.stderr)

    def test_unreadable_registered_repositories_are_skipped_with_a_warning(
        self,
    ) -> None:
        self.new_worktree()
        gone = self.root / "gone"
        plain = self.root / "plain"
        plain.mkdir()
        entries = {
            **self.registry_entries(),
            "gone": {"path": str(gone)},
            "plain": {"path": str(plain)},
        }
        self.write_registry(json.dumps({"repositories": entries}))

        result = self.run_ok("list", "--json")

        self.assertEqual(
            [row["label"] for row in json.loads(result.stdout)], [self.label]
        )
        for name, folder, reason in (
            ("gone", gone, "it does not exist"),
            ("plain", plain, "it is not a jj repository"),
        ):
            self.assertIn(
                f"warning: skipping registered repository {folder}: {reason}; unregister it with: worktrees repo remove {name}",
                result.stderr,
            )
        _ = self.run_ok("repo", "remove", "gone")
        self.assertEqual(self.repo_list(), [f"repo   {self.repo}", f"plain  {plain}"])

    def test_repo_remove_lists_the_worktrees_it_stops_managing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("new", "a2")

        result = self.run_ok("repo", "remove", "repo", cwd=self.root)

        self.assertEqual(
            result.stdout.splitlines(),
            [
                f"Unregistered {self.repo}",
                "Its 2 worktrees are no longer managed; they stay on disk with their work:",
                f"  {self.label}  {self.worktree}  (open in 1 Rex session, which stays open)",
                f"  {self.repo_name}/a2  {self.worktree.parent / 'a2'}",
                f"To manage them again, run: worktrees repo add --name repo {self.repo}",
            ],
        )
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())
        self.assertEqual(
            json.loads(self.run_ok("list", "--json", cwd=self.root).stdout), []
        )

    def test_repo_remove_refuses_a_repository_that_is_not_registered(self) -> None:
        result = self.run_cli("repo", "remove")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"{self.repo} is not registered; see the registered repositories with: worktrees repo list",
            result.stderr,
        )
        by_name = self.run_cli("repo", "remove", "nope")
        self.assertEqual(by_name.returncode, 1)
        self.assertIn(
            "no repository is registered as nope; see the registered repositories",
            by_name.stderr,
        )

    # Herdr

    def new_herdr_worktree(self, name: str = "a1") -> str:
        """Create worktree NAME open in one Herdr space and no Rex session; return the space's ID."""
        _ = self.run_ok("new", name)
        _ = self.run_ok("open", name, "--app", "herdr", REX_BLOCK="")
        return str(self.herdr_spaces()[-1]["id"])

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
                # Opened by hand in the worktree's folder, renamed, or on another machine.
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

    # rename

    def git_worktrees(self) -> str:
        return subprocess.run(
            ["git", "worktree", "list"],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        ).stdout

    def test_rename_renames_the_workspace_and_every_session_and_space_keeping_the_folder(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        session_ids = [
            session["session_id"]
            for session in self.sessions()
            if session["label"] == self.label
        ]
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:dup", "label": self.label},
            ],
            clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT],
        )
        git_worktrees = self.git_worktrees()
        new_label = f"{self.repo_name}/nice"

        result = self.run_ok("rename", "a1", "nice")

        self.assertEqual(
            result.stdout,
            f"Renamed {self.label} to {new_label}, with 2 Rex sessions and 1 Herdr space; "
            + f"its folder stays ~/.worktrees/{self.repo_folder}/a1\n",
        )
        self.assertEqual(
            [(worktree["label"], worktree["path"]) for worktree in self.ls_json()],
            [(new_label, str(self.worktree))],
        )
        self.assertEqual(
            self.sessions(),
            [
                UNRELATED_SESSION,
                *(
                    {"session_id": session_id, "label": new_label}
                    for session_id in session_ids
                ),
                {"session_id": "session:dup", "label": new_label},
            ],
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), (space_id, new_label)],
        )
        self.assertEqual(self.git_worktrees(), git_worktrees)
        self.assertTrue((self.worktree / "tracked").exists())
        listed = self.run_ok("list").stdout.splitlines()[1]
        self.assertEqual(listed.split()[:2], [new_label, "free"])
        self.assertIn("Rex (2), Herdr", listed)

    def test_rename_open_in_no_app_says_so(self) -> None:
        _ = self.run_ok("new", "a1")

        result = self.run_ok("rename", self.label, "nice", cwd=self.root)

        self.assertEqual(
            result.stdout,
            f"Renamed {self.label} to {self.repo_name}/nice; no session or space was renamed; "
            + f"its folder stays ~/.worktrees/{self.repo_folder}/a1\n",
        )

    def test_rename_without_a_herdr_window_says_nothing_about_herdr(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "a1", "nice", HERDR_STUB_NO_WINDOW="1")

        self.assertIn(", with 1 Rex session; its folder stays", result.stdout)
        self.assertNotIn("Herdr", result.stdout + result.stderr)

    def test_rename_keeps_sessions_already_labelled_with_the_new_name(self) -> None:
        self.new_worktree()
        new_label = f"{self.repo_name}/nice"
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:left", "label": new_label},
            ],
            clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT],
        )

        result = self.run_ok("rename", "a1", "nice")

        self.assertIn(
            f", with 1 Rex session; 1 Rex session already named {new_label} now belongs to it;",
            result.stdout,
        )
        self.assertNotIn(
            ["session", "rename", "session:left", new_label], self.rex_calls()
        )
        self.assertEqual(
            sum(session["label"] == new_label for session in self.sessions()), 2
        )

    def test_rename_to_its_own_name_changes_nothing(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "a1", "a1")

        self.assertEqual(
            result.stdout, f"{self.label} already has that name; nothing to rename\n"
        )
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])

    def test_rename_refuses_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("new", "a2")
        _ = self.run_ok("new", "gone")
        shutil.rmtree(self.worktree.parent / "gone")
        sessions = self.sessions()

        refused_names = [
            (
                ("a1", "a/b"),
                "the name must be one path component that does not start with -",
            ),
            (
                ("a1", "--", "-x"),
                "the name must be one path component that does not start with -",
            ),
            (
                ("a1", "default"),
                "default names this repository's main checkout; choose another name",
            ),
            (
                ("a1", "a2"),
                f"{self.repo_name}/a2 already exists; open it with: worktrees open {self.repo_name}/a2",
            ),
            (("a1", "gone"), "jj still records workspace gone, but its folder"),
        ]
        results: list[tuple[tuple[str, ...], subprocess.CompletedProcess[str], str]] = [
            (arguments, self.run_cli("rename", *arguments), message)
            for arguments, message in refused_names
        ]
        results.append(
            (
                ("REX_STUB_DOWN",),
                self.run_cli("rename", "a1", "nice", REX_STUB_DOWN="1"),
                "could not connect to the Rex server",
            )
        )
        results.append(
            (
                ("HERDR_STUB_BROKEN",),
                self.run_cli("rename", "a1", "nice", HERDR_STUB_BROKEN="1"),
                "herdr-app ls failed: the window did not answer",
            )
        )

        for case, result, message in results:
            with self.subTest(case=case):
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(message, result.stderr)
        self.assertEqual(
            sorted(self.workspace_names()), ["a1", "a2", "default", "gone"]
        )
        self.assertEqual(self.sessions(), sessions)
        self.assertIn(
            f"jj -R {self.repo} workspace forget gone",
            self.run_cli("rename", "a1", "gone").stderr,
        )

        with_blank_id = [*sessions, {"session_id": "", "label": self.label}]
        self.set_rex(
            sessions=with_blank_id, clients=[LOCAL_APP, REMOTE_APP, CLI_CLIENT]
        )
        spaces = self.herdr_spaces()
        blank_id = self.run_cli("rename", "a1", "nice")
        self.assertEqual(blank_id.returncode, 1, blank_id.stdout)
        self.assertIn(
            f"Rex listed a session {self.label} without an ID", blank_id.stderr
        )
        self.assertEqual(
            sorted(self.workspace_names()), ["a1", "a2", "default", "gone"]
        )
        self.assertEqual(self.sessions(), with_blank_id)
        self.assertEqual(self.herdr_spaces(), spaces)

        unparsed = self.run_cli("rename", "a1", "-x")
        self.assertEqual(unparsed.returncode, 2)
        self.assertIn("unrecognized arguments: -x", unparsed.stderr)

    def test_rename_checks_the_new_name_in_the_worktrees_own_repository(self) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("new", "a2")
        other = self.root / "other"
        _ = subprocess.run(
            ["jj", "git", "init", str(other)],
            env=self.env,
            check=True,
            capture_output=True,
        )
        _ = self.run_ok("repo", "add", cwd=other)

        taken = self.run_cli("rename", self.label, "a2", cwd=other)
        renamed = self.run_ok("rename", self.label, "nice", cwd=other)

        self.assertEqual(taken.returncode, 1)
        self.assertIn(f"{self.repo_name}/a2 already exists", taken.stderr)
        self.assertIn(f"Renamed {self.label} to {self.repo_name}/nice", renamed.stdout)
        self.assertIn("nice", self.workspace_names())

    def test_rename_reports_a_space_that_kept_the_old_label_with_the_command_that_renames_it(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")
        new_label = f"{self.repo_name}/nice"

        result = self.run_cli("rename", "a1", "nice", HERDR_STUB_FAIL_RENAME="1")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"Renamed {self.label} to {new_label}, with 1 Rex session;", result.stdout
        )
        command = shlex.join(
            [
                "herdr-app",
                "do",
                "space.rename",
                json.dumps({"id": space_id, "name": new_label}),
            ]
        )
        self.assertIn(f"1 Herdr space kept the label {self.label}", result.stderr)
        self.assertIn(
            f"- Herdr space {space_id}: herdr-app do space.rename failed: the space is busy",
            result.stderr,
        )
        self.assertIn(f"rename it with: {command}", result.stderr)
        self.assertIn("nice", self.workspace_names())
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", new_label]
        )

    def test_rename_without_a_worktree_picks_one_with_fzf(self) -> None:
        self.new_worktree()

        result = self.run_ok("rename", "nice", FAKE_FZF_PICK=self.label)

        self.assertIn(f"Renamed {self.label} to {self.repo_name}/nice", result.stdout)

    def test_rename_help_says_the_folder_keeps_its_path(self) -> None:
        help_text = " ".join(self.run_ok("rename", "--help").stdout.split())

        self.assertIn(
            "Rename a worktree and every Rex session and Herdr space it is open in; its folder keeps its path and its name.",
            help_text,
        )
        self.assertIn("OLD NAME in the current repository, or REPO/NAME", help_text)
        self.assertIn("NEW its new name, one path component", help_text)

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

    # label limit

    def name_for_label_bytes(self, label_bytes: int, *, fill: str = "n") -> str:
        """Return a worktree NAME, of FILL characters padded with n, whose label in this repository is LABEL_BYTES UTF-8 bytes."""
        room = label_bytes - len(f"{self.repo_name}/".encode())
        fill_bytes = len(fill.encode())
        self.assertGreater(
            room, fill_bytes, "the test repository's path leaves no room for a name"
        )
        return fill * (room // fill_bytes) + "n" * (room % fill_bytes)

    def label_limit_refusal(self, name: str) -> str:
        """Return what new and rename say when NAME makes a label longer than Rex accepts."""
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
        # new registers the repository under its folder name; 127 bytes, so REPO/ fills Rex's 128.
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

    # migrate

    def old_registry_repository(
        self, relative: str, worktree: str
    ) -> tuple[Path, Path]:
        """Create repository ~/RELATIVE with a worktree WORKTREE where jjx would put it, and list it in the old registry.

        Returns the main checkout and the worktree's folder.
        """
        checkout = self.init_repository(self.root / "home" / relative)
        folder = self.root / "home" / ".worktrees" / relative / worktree
        folder.parent.mkdir(parents=True, exist_ok=True)
        _ = self.jj(checkout, "workspace", "add", "--name", worktree, str(folder))
        self.old_registry().parent.mkdir(parents=True, exist_ok=True)
        with self.old_registry().open("a") as file:
            _ = file.write(f"~/{relative}\n")
        return checkout, folder

    def test_migrate_names_clashing_folders_and_relabels_path_based_sessions_and_spaces(
        self,
    ) -> None:
        _, folder_a = self.old_registry_repository("projects/a/x", "w1")
        _, folder_b = self.old_registry_repository("projects/b/x", "w2")
        self.set_rex(
            sessions=[
                UNRELATED_SESSION,
                {"session_id": "session:a", "label": "projects/a/x/w1"},
                {"session_id": "session:b", "label": "projects/b/x/w2"},
            ],
            clients=[LOCAL_APP],
        )
        self.set_herdr(
            spaces=[
                UNRELATED_SPACE,
                herdr_space("spca", "projects/a/x/w1", str(folder_a)),
            ]
        )
        old_registry = self.old_registry().read_text()
        changes = [
            "Register ~/projects/a/x as x",
            "Register ~/projects/b/x as b-x",
            f"Stop reading {self.old_registry()}, which stays as it is and can be deleted",
            "Rename Rex session projects/a/x/w1 to x/w1",
            "Rename Rex session projects/b/x/w2 to b-x/w2",
            "Rename Herdr space projects/a/x/w1 to x/w1",
        ]

        dry = self.run_ok("repo", "migrate", "--dry-run")

        self.assertEqual(
            dry.stdout.splitlines(), [*changes, "Dry run; nothing changed."]
        )
        self.assertEqual(dry.stderr, "")
        self.assertFalse(self.registry().exists())
        self.assertEqual([call for call in self.rex_calls() if call[0] != "ls"], [])
        self.assertEqual(self.herdr_actions(), [])

        migrated = self.run_ok("repo", "migrate")

        self.assertEqual(migrated.stdout.splitlines(), changes)
        self.assertEqual(
            self.registry().read_text(),
            '{\n  "repositories": {\n    "x": {\n      "path": "~/projects/a/x"\n    },\n'
            + '    "b-x": {\n      "path": "~/projects/b/x"\n    }\n  }\n}\n',
        )
        self.assertEqual(self.old_registry().read_text(), old_registry)
        self.assertEqual(
            [(session["session_id"], session["label"]) for session in self.sessions()],
            [
                ("session:mine", "dotfiles"),
                ("session:a", "x/w1"),
                ("session:b", "b-x/w2"),
            ],
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), ("spca", "x/w1")],
        )
        self.assertEqual(
            [(row["label"], row["path"], row["open"]) for row in self.ls_json()],
            [
                ("b-x/w2", str(folder_b), [{"app": "rex", "id": "session:b"}]),
                (
                    "x/w1",
                    str(folder_a),
                    [{"app": "rex", "id": "session:a"}, {"app": "herdr", "id": "spca"}],
                ),
            ],
        )

        again = self.run_ok("repo", "migrate")
        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertEqual(again.stderr, "")

    def test_migrate_relabels_every_path_based_label_once_then_leaves_one_another_worktree_has(
        self,
    ) -> None:
        _ = self.old_registry_repository("projects/foo", "w")
        _, folder = self.old_registry_repository("foo", "w")
        self.set_rex(
            sessions=[
                {"session_id": "session:deep", "label": "projects/foo/w"},
                {"session_id": "session:top", "label": "foo/w"},
            ],
            clients=[LOCAL_APP],
        )

        migrated = self.run_ok("repo", "migrate")

        self.assertIn("Register ~/foo as home-foo", migrated.stdout)
        self.assertEqual(
            [(session["session_id"], session["label"]) for session in self.sessions()],
            [("session:deep", "foo/w"), ("session:top", "home-foo/w")],
        )

        # A session left under foo/w by an older worktrees now belongs to ~/projects/foo's worktree.
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:late", "label": "foo/w"},
            ],
            clients=[LOCAL_APP],
        )
        again = self.run_ok("repo", "migrate")

        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertIn(
            "left 2 Rex sessions labelled foo/w to worktree foo/w at ~/.worktrees/projects/foo/w, whose label it is; "
            + "if meant for worktree home-foo/w at ~/.worktrees/foo/w, whose old path-based label it was, relabel by hand:\n"
            + "  rex session rename session:deep home-foo/w\n  rex session rename session:late home-foo/w\n",
            again.stderr,
        )
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertTrue(folder.is_dir())

    def test_migrate_converts_without_an_app_and_relabels_it_on_a_later_run(
        self,
    ) -> None:
        _, folder = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": "projects/x/w"}],
            clients=[LOCAL_APP],
        )
        self.set_herdr(spaces=[herdr_space("spcx", "projects/x/w", str(folder))])

        without_rex = self.run_ok("repo", "migrate", REX_STUB_DOWN="1")
        without_herdr = self.run_ok("repo", "migrate", HERDR_STUB_NO_WINDOW="1")
        done = self.run_ok("repo", "migrate")

        self.assertEqual(
            without_rex.stdout.splitlines()[-1:] + without_rex.stderr.splitlines(),
            [
                "Rename Herdr space projects/x/w to x/w",
                "worktrees: Rex not checked: rex ls --json failed: error: could not connect to the Rex server; "
                + "run worktrees repo migrate again to relabel its sessions",
            ],
        )
        self.assertEqual(
            without_herdr.stdout, "Rename Rex session projects/x/w to x/w\n"
        )
        self.assertEqual(
            without_herdr.stderr,
            "worktrees: Herdr not checked: no window is open; run worktrees repo migrate again to relabel its spaces\n",
        )
        self.assertEqual(done.stdout, "Nothing to migrate\n")
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})
        self.assertEqual([session["label"] for session in self.sessions()], ["x/w"])
        self.assertEqual([space["name"] for space in self.herdr_spaces()], ["x/w"])

    def test_migrate_refuses_to_relabel_a_surface_without_an_id_but_converts(
        self,
    ) -> None:
        _ = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "", "label": "projects/x/w"}], clients=[LOCAL_APP]
        )

        result = self.run_cli("repo", "migrate")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("Rex listed a session projects/x/w without an ID", result.stderr)
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )

    def test_migrate_reports_a_failed_relabel_with_its_hand_command(self) -> None:
        _ = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": "projects/x/w"}],
            clients=[LOCAL_APP],
        )

        result = self.run_cli("repo", "migrate", REX_STUB_FAIL_RENAME="1")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("Rename Rex session projects/x/w to x/w", result.stdout)
        self.assertIn(
            "1 Rex session kept a path-based label; rename it by hand:\n"
            + "- Rex session session:x: rex session rename session:x failed: error: the session is busy\n"
            + "  rename it with: rex session rename session:x x/w",
            result.stderr,
        )
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})

    def test_migrate_refuses_names_it_cannot_generate_and_writes_nothing(self) -> None:
        self.old_registry().parent.mkdir(parents=True)
        _ = self.old_registry().write_text(
            "# mine\n~/p/x\n~/q/x\n~/r/q/x\n~/-dash\n~/p/x/\n"
        )

        result = self.run_cli("repo", "migrate")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn(
            f"cannot name every repository in {self.old_registry()}:\n"
            + "- ~/r/q/x: q-x already names ~/q/x\n"
            + "- ~/-dash: '-dash' is not one path component that does not start with -\n"
            + f"write {self.registry()} by hand instead",
            result.stderr,
        )
        self.assertEqual(result.stdout, "")
        self.assertFalse(self.registry().exists())

    def test_migrate_warns_about_a_label_too_long_or_a_missing_folder_and_still_converts(
        self,
    ) -> None:
        name = "n" * 127
        _ = self.old_registry_repository("projects/x", name)
        with self.old_registry().open("a") as file:
            _ = file.write("~/gone\n")

        result = self.run_ok("repo", "migrate")

        self.assertIn(
            "Register ~/projects/x as x\nRegister ~/gone as gone\n", result.stdout
        )
        self.assertIn(
            f"worktrees: warning: x/{name} is 129 bytes; Rex session labels hold at most 128, "
            + f"so give it a name of at most 126 bytes with: worktrees rename x/{name} NEW",
            result.stderr,
        )
        self.assertIn(
            "worktrees: warning: skipping registered repository ~/gone: it does not exist; "
            + "unregister it with: worktrees repo remove gone",
            result.stderr,
        )
        self.assertEqual(
            self.registry_entries(),
            {"x": {"path": "~/projects/x"}, "gone": {"path": "~/gone"}},
        )

    def test_migrate_relabels_only_in_apps_whose_label_limit_the_current_label_fits(
        self,
    ) -> None:
        name = "n" * 127
        _, folder = self.old_registry_repository("projects/x", name)
        path_label = f"projects/x/{name}"
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": path_label}],
            clients=[LOCAL_APP],
        )
        self.set_herdr(spaces=[herdr_space("spcx", path_label, str(folder))])
        warning = (
            f"worktrees: warning: x/{name} is 129 bytes; Rex session labels hold at most 128, "
            + f"so give it a name of at most 126 bytes with: worktrees rename x/{name} NEW"
        )

        migrated = self.run_ok("repo", "migrate")

        self.assertIn(f"Rename Herdr space {path_label} to x/{name}\n", migrated.stdout)
        self.assertNotIn("Rename Rex session", migrated.stdout)
        self.assertIn(warning, migrated.stderr)
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertEqual(
            [session["label"] for session in self.sessions()], [path_label]
        )
        self.assertEqual(
            [space["name"] for space in self.herdr_spaces()], [f"x/{name}"]
        )

        # A later run, which does not convert, still warns about the session it leaves.
        again = self.run_ok("repo", "migrate")

        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertIn(warning, again.stderr)
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertEqual(
            [session["label"] for session in self.sessions()], [path_label]
        )

    def test_migrate_with_nothing_registered_has_nothing_to_migrate(self) -> None:
        result = self.run_ok("repo", "migrate")

        self.assertEqual(result.stdout, "Nothing to migrate\n")
        self.assertFalse(self.registry().exists())
        self.assertEqual(self.rex_calls(), [])

    # repo rename

    def relabel_calls(self) -> list[object]:
        """Return the last command's calls that relabel a Rex session or a Herdr space."""
        rex = [call for call in self.rex_calls() if call[:2] == ["session", "rename"]]
        herdr = [
            action for action in self.herdr_actions() if action[0] == "space.rename"
        ]
        return [*rex, *herdr]

    def test_repo_rename_relabels_every_session_and_space_and_keeps_the_entry(
        self,
    ) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("open", "a1", "--app", "rex", "--app", "herdr")
        _ = self.run_ok("new", "a2")
        _ = self.run_ok("open", "a2", "--app", "rex")
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:dup", "label": "repo/a1"},
                {"session_id": "session:kept", "label": "m/a2"},
                {"session_id": "session:noworktree", "label": "repo/other"},
            ],
            clients=[LOCAL_APP],
        )
        remote = herdr_space("spcremote", "repo/a1", str(self.worktree), machine="vps")
        self.set_herdr(spaces=[*self.herdr_spaces(), remote])
        space_id = str(self.herdr_spaces()[1]["id"])
        self.write_registry(
            json.dumps(
                {
                    "top": 1,
                    "repositories": {
                        "first": {"path": "~/first"},
                        "repo": {"path": str(self.repo), "color": "red"},
                        "last": {"path": "~/last"},
                    },
                }
            )
        )
        git_worktrees = self.git_worktrees()
        paths = [row["path"] for row in self.ls_json()]

        result = self.run_ok("repo", "rename", "repo", "m")

        self.assertEqual(
            result.stdout,
            "Renamed repository repo to m, with 4 Rex sessions and 1 Herdr space\n",
        )
        self.assertEqual(result.stderr, "")
        self.assertEqual(
            json.loads(self.registry().read_text()),
            {
                "top": 1,
                "repositories": {
                    "first": {"path": "~/first"},
                    "m": {"path": str(self.repo), "color": "red"},
                    "last": {"path": "~/last"},
                },
            },
        )
        self.assertEqual(list(self.registry_entries()), ["first", "m", "last"])
        self.assertEqual(
            [session["label"] for session in self.sessions()],
            ["dotfiles", "m/a1", "m/a2", "m/a1", "m/a2", "repo/other"],
        )
        self.assertNotIn(
            ["session", "rename", "session:kept", "m/a2"], self.rex_calls()
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), (space_id, "m/a1"), ("spcremote", "repo/a1")],
        )
        self.assertEqual(
            [(row["label"], row["path"]) for row in self.ls_json()],
            [("m/a1", paths[0]), ("m/a2", paths[1])],
        )
        self.assertEqual(self.git_worktrees(), git_worktrees)

    def test_repo_rename_without_a_herdr_window_relabels_rex_alone(self) -> None:
        self.new_worktree()

        result = self.run_ok("repo", "rename", "repo", "m", HERDR_STUB_NO_WINDOW="1")

        self.assertEqual(
            result.stdout, "Renamed repository repo to m, with 1 Rex session\n"
        )
        self.assertEqual(result.stderr, "")
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", "m/a1"]
        )

    def test_repo_rename_refuses_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("open", "a1", "--app", "herdr")
        other = self.init_repository(self.root / "other")
        _ = self.run_ok("repo", "add", cwd=other)
        registry = self.registry().read_text()
        sessions = self.sessions()
        spaces = self.herdr_spaces()
        long_name = "n" * 126  # n.../a1 is 129 bytes

        cases: list[tuple[str, Callable[[], subprocess.CompletedProcess[str]], str]] = [
            (
                "OLD not registered",
                lambda: self.run_cli("repo", "rename", "nope", "m"),
                "no repository is registered as nope; see the registered repositories with: worktrees repo list",
            ),
            (
                "NEW with a slash",
                lambda: self.run_cli("repo", "rename", "repo", "a/b"),
                "repository name 'a/b' must be one path component that does not start with -",
            ),
            (
                "NEW starting with -",
                lambda: self.run_cli("repo", "rename", "repo", "--", "-x"),
                "repository name '-x' must be one path component that does not start with -",
            ),
            (
                "NEW taken",
                lambda: self.run_cli("repo", "rename", "repo", "other"),
                f"other already names the repository {other}; choose another name",
            ),
            (
                "label too long",
                lambda: self.run_cli("repo", "rename", "repo", long_name),
                f"{long_name}/a1 is 129 bytes; Rex session labels hold at most 128, "
                + "so give the repository a name of at most 125 bytes",
            ),
            (
                "Rex down",
                lambda: self.run_cli("repo", "rename", "repo", "m", REX_STUB_DOWN="1"),
                "could not connect to the Rex server",
            ),
            (
                "Herdr failing",
                lambda: self.run_cli(
                    "repo", "rename", "repo", "m", HERDR_STUB_BROKEN="1"
                ),
                "herdr-app ls failed: the window did not answer",
            ),
        ]
        for case, run, message in cases:
            with self.subTest(case=case):
                result = run()

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(message, result.stderr)
                self.assertEqual(self.relabel_calls(), [])
                self.assertEqual(self.registry().read_text(), registry)

        for blank in ("repo/a1", "m/a1"):
            with self.subTest(blank=blank):
                self.set_rex(
                    sessions=[*sessions, {"session_id": "", "label": blank}],
                    clients=[LOCAL_APP],
                )

                result = self.run_cli("repo", "rename", "repo", "m")

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(
                    f"Rex listed a session {blank} without an ID", result.stderr
                )
                self.assertEqual(self.relabel_calls(), [])
                self.assertEqual(self.registry().read_text(), registry)
        self.set_rex(sessions=sessions, clients=[LOCAL_APP])

        # A folder that exists but holds no jj repository may still have worktrees whose labels would go stale.
        jj_store = self.repo / ".jj"
        hidden_store = self.root / "hidden-jj"
        _ = jj_store.rename(hidden_store)
        try:
            unlistable = self.run_cli("repo", "rename", "repo", "m")
        finally:
            _ = hidden_store.rename(jj_store)
        self.assertEqual(unlistable.returncode, 1, unlistable.stdout)
        self.assertIn(
            f"could not list the worktrees of repo at {self.repo}: it is not a jj repository; nothing changed",
            unlistable.stderr,
        )
        self.assertEqual(self.relabel_calls(), [])
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.sessions(), sessions)
        self.assertEqual(self.herdr_spaces(), spaces)

        # A worktree whose own name fills the limit leaves room for no repository name.
        full_name = "n" * 127
        _ = self.add_outside_worktree(full_name)
        no_room = self.run_cli("repo", "rename", "repo", "m")
        self.assertEqual(no_room.returncode, 1, no_room.stdout)
        self.assertIn(
            f"m/{full_name} is 129 bytes; Rex session labels hold at most 128, and /{full_name} alone leaves no room "
            + f"for a repository name; rename the worktree first with: worktrees rename repo/{full_name} NEW",
            no_room.stderr,
        )
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.sessions(), sessions)
        self.assertEqual(self.herdr_spaces(), spaces)

    def test_repo_rename_to_its_own_name_changes_nothing(self) -> None:
        self.new_worktree()
        registry = self.registry().read_text()

        result = self.run_ok("repo", "rename", "repo", "repo")

        self.assertEqual(
            result.stdout, "Repository repo already has that name; nothing to rename\n"
        )
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])
        self.assertEqual(self.registry().read_text(), registry)

    def test_repo_rename_of_a_repository_whose_folder_is_gone_renames_its_entry_alone(
        self,
    ) -> None:
        gone = self.root / "gone"
        self.write_registry(json.dumps({"repositories": {"gone": {"path": str(gone)}}}))

        result = self.run_ok(
            "repo", "rename", "gone", "g", REX_STUB_DOWN="1", HERDR_STUB_BROKEN="1"
        )

        self.assertEqual(
            result.stdout,
            "Renamed repository gone to g; no session or space was renamed\n",
        )
        self.assertEqual(self.registry_entries(), {"g": {"path": str(gone)}})
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])

    def test_repo_rename_reports_a_space_that_kept_its_label_with_the_command_that_renames_it(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")

        result = self.run_cli("repo", "rename", "repo", "m", HERDR_STUB_FAIL_RENAME="1")

        command = shlex.join(
            [
                "herdr-app",
                "do",
                "space.rename",
                json.dumps({"id": space_id, "name": "m/a1"}),
            ]
        )
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(
            result.stdout, "Renamed repository repo to m, with 1 Rex session\n"
        )
        self.assertIn(
            "1 Herdr space kept a label under repo/, which no worktree has now; rename it by hand:\n"
            + f"- Herdr space {space_id}: herdr-app do space.rename failed: the space is busy\n"
            + f"  rename it with: {command}",
            result.stderr,
        )
        self.assertEqual(self.registry_entries(), {"m": {"path": str(self.repo)}})
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", "m/a1"]
        )

    def test_repo_rename_help_describes_relabelling(self) -> None:
        def help_of(*command: str) -> str:
            return " ".join(
                self.run_ok(*command, "--help", COLUMNS="1000").stdout.split()
            )

        rename = help_of("repo", "rename")

        self.assertIn(
            "Rename a registered repository and relabel its worktrees' Rex sessions and Herdr spaces "
            + "from OLD/<worktree name> to NEW/<worktree name>, in place. "
            + "The registry entry keeps its place, its path, and its other fields; no folder moves.",
            rename,
        )
        self.assertIn(
            "OLD the repository's registered name, as worktrees repo list --names prints it",
            rename,
        )
        self.assertIn(
            "NEW its new name, one path component that does not start with -", rename
        )
        self.assertIn("rename a registered repository and relabel", help_of("repo"))


if __name__ == "__main__":
    _ = unittest.main()
