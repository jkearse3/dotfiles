"""Preview and apply Codex skill settings for one Git repository."""

from __future__ import annotations

import argparse
import copy
import fcntl
import hashlib
import json
import os
import stat
import subprocess
import sys
import tempfile
import tomllib
from contextlib import ExitStack
from pathlib import Path
from typing import cast

import tomlkit
from tomlkit.exceptions import TOMLKitError

from .skills import History, Plan, path_rules, prune, sync

GIT = os.environ.get("CODEX_WORKTREE_GIT", "git")


def parser() -> argparse.ArgumentParser:
    cli = argparse.ArgumentParser(description=__doc__)
    commands = cli.add_subparsers(dest="command", required=True)
    _ = commands.add_parser("status", help="show sync and prune previews")
    for name, help_text in (
        ("sync", "match linked worktrees to the primary checkout"),
        ("prune", "remove unchanged copies for deleted worktrees"),
    ):
        command = commands.add_parser(name, help=help_text)
        _ = command.add_argument(
            "--apply", action="store_true", help="write the previewed changes"
        )
    prepare = commands.add_parser("prepare", help="sync only a new linked worktree")
    _ = prepare.add_argument("path", type=Path)
    hook = commands.add_parser("post-checkout", help="handle Git's post-checkout hook")
    _ = hook.add_argument("hook_arguments", nargs="*")
    return cli


def completion_parser() -> argparse.ArgumentParser:
    from argparse_completions import Directories, argument, complete_with

    cli = parser()
    complete_with(argument(cli, "prepare", "path"), Directories())
    return cli


def main() -> int:
    args = parser().parse_args()
    automatic = args.command in ("prepare", "post-checkout")
    if args.command == "post-checkout":
        match args.hook_arguments:
            case [previous, _, "1"] if previous and not previous.strip("0"):
                pass
            case _:
                return 0
    try:
        run(
            args.command,
            getattr(args, "path", Path.cwd()),
            automatic or getattr(args, "apply", False),
        )
    except (
        OSError,
        TypeError,
        ValueError,
        TOMLKitError,
        subprocess.CalledProcessError,
    ) as error:
        print(f"codex-worktree: {error}", file=sys.stderr)
        if automatic:
            print("warning: retry with codex-worktree sync", file=sys.stderr)
            return 0
        return 1
    return 0


def worktrees(cwd: Path) -> list[Path]:
    """The first record is the primary checkout. Bare repositories have none."""
    for variable in subprocess.check_output(
        [GIT, "rev-parse", "--local-env-vars"]
    ).splitlines():
        _ = os.environ.pop(os.fsdecode(variable), None)
    raw = subprocess.check_output(
        [GIT, "worktree", "list", "--porcelain", "-z"], cwd=cwd
    )
    roots: list[Path] = []
    for record in raw.rstrip(b"\0").split(b"\0\0"):
        first, *fields = record.split(b"\0")
        if b"bare" in fields:
            return []
        if not first.startswith(b"worktree /"):
            raise ValueError("cannot identify Git worktrees")
        roots.append(Path(os.fsdecode(first.removeprefix(b"worktree "))))
    return roots


def live_checkout(root: Path, common: Path) -> bool:
    """A stale registration may now point to an unrelated clone."""
    if not (root / ".git").exists():
        return False
    result = subprocess.run(
        [
            GIT,
            "rev-parse",
            "--path-format=absolute",
            "--git-common-dir",
            "--show-toplevel",
        ],
        cwd=root,
        stdout=subprocess.PIPE,
        check=False,
    )
    if result.returncode != 0:
        return False
    match os.fsdecode(result.stdout).splitlines():
        case [directory, top]:
            return Path(top) == root and Path(directory).samefile(common)
        case _:
            return False


def read_history(path: Path) -> History:
    try:
        data = cast(History, json.loads(path.read_bytes()))
    except FileNotFoundError:
        return {}
    if not isinstance(data, dict):
        raise TypeError(f"invalid history: {path}")
    for root, copies in data.items():
        if not Path(root).is_absolute() or not isinstance(copies, dict):
            raise ValueError(f"invalid worktree in {path}")
        for relative, enabled in copies.items():
            skill = Path(relative)
            if (
                skill.is_absolute()
                or ".." in skill.parts
                or skill.name != "SKILL.md"
                or not isinstance(enabled, bool)
            ):
                raise ValueError(f"invalid skill in {path}")
    return data


def write_atomic(path: Path, content: str, mode: int = 0o600) -> None:
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as stream:
        temporary = Path(stream.name)
        try:
            _ = stream.write(content.encode())
            stream.flush()
            temporary.chmod(mode)
            _ = temporary.replace(path)
        finally:
            temporary.unlink(missing_ok=True)


def run(command: str, cwd: Path, apply: bool) -> None:
    home = Path(os.environ.get("CODEX_HOME", str(Path.home() / ".codex")))
    config = home / "config.toml"
    automatic = command in ("prepare", "post-checkout")
    if not config.exists():
        if not automatic:
            print(f"No Codex config at {config}")
        return
    state = Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local/state")))
    if not home.is_absolute() or not state.is_absolute():
        raise ValueError("CODEX_HOME and XDG_STATE_HOME must be absolute")
    state = state / "codex-worktree"
    with ExitStack() as stack:
        if apply:
            state.mkdir(parents=True, exist_ok=True, mode=0o700)
            lock = stack.enter_context((state / "lock").open("a"))
            fcntl.flock(lock, fcntl.LOCK_EX)
        roots = worktrees(cwd)
        if not bool(roots):
            return
        main = roots[0]
        if automatic and cwd.resolve() not in roots[1:]:
            return
        key = hashlib.sha256(
            os.fsencode(config.resolve()) + b"\0" + os.fsencode(main)
        ).hexdigest()
        record = state / f"{key}.json"
        original = config.read_bytes()
        # tomlkit inserts the next array table immediately after the final token.
        text = original.decode()
        document = tomlkit.parse(text if text.endswith("\n") else text + "\n")
        rules = path_rules(document)
        before = read_history(record)
        history = copy.deepcopy(before)
        plans: list[Plan] = []
        if command != "prune":
            common = Path(
                os.fsdecode(
                    subprocess.check_output(
                        [
                            GIT,
                            "rev-parse",
                            "--path-format=absolute",
                            "--git-common-dir",
                        ],
                        cwd=cwd,
                    )
                ).removesuffix("\n")
            )
            if not live_checkout(main, common):
                raise ValueError(f"primary checkout unavailable: {main}")
            targets = [
                root
                for root in roots[1:]
                if (not automatic or root == cwd.resolve())
                and live_checkout(root, common)
            ]
            plans.append(sync(main, roots, targets, rules, history))
        if command in ("prune", "status"):
            plans.append(prune(roots, rules, history))
        messages = [message for plan in plans for message in plan.messages]
        for message in messages:
            print(message, file=sys.stderr if automatic else sys.stdout)
        if not apply:
            print("Preview only" if bool(messages) else "No changes")
            return
        plan = plans[0]
        if bool(plan.insert) or bool(plan.remove):
            if not stat.S_ISREG(config.lstat().st_mode):
                raise ValueError(f"refusing to replace non-regular config: {config}")
            content = plan.render(document)
            _ = tomllib.loads(content)
            if config.read_bytes() != original:
                raise ValueError(f"{config} changed during sync, retry")
            write_atomic(config, content, stat.S_IMODE(config.stat().st_mode))
        if before != history:
            write_atomic(record, json.dumps(history, indent=2, sort_keys=True) + "\n")
