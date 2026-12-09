"""Dispatch the jjx command hierarchy directly to Python command handlers."""

from __future__ import annotations

import argparse
import sys
from collections.abc import Callable, Sequence
from dataclasses import dataclass
from typing import Protocol, TextIO

from .commands import (
    bookmark_backup,
    bookmark_land,
    bookmark_queries,
    description_format,
    ensure,
    interactive,
    pull,
    workspace_add,
    workspace_remove,
)


class CommandHandler(Protocol):
    """A jjx leaf handler that reports completion with an integer exit status."""

    def __call__(self, arguments: Sequence[str], *, prog: str) -> int:
        """Run one leaf command using PROG in help and diagnostics."""
        ...


type ParserFactory = Callable[[str], argparse.ArgumentParser]
"""Build a leaf's argument parser, given the program name its help shows."""


@dataclass(frozen=True)
class Command:
    """Describe one jjx leaf command, its in-process handler, and its arguments.

    ``parser`` builds the parser the handler parses with; shell completion is
    generated from it. A leaf that forwards its arguments to jj unparsed has a
    parser describing them, used only for completion. ``argparse.ArgumentParser``
    itself is the parser of a leaf that takes no arguments.
    """

    path: tuple[str, ...]
    description: str
    handler: CommandHandler
    parser: ParserFactory

    @classmethod
    def define(
        cls,
        path: str,
        description: str,
        handler: CommandHandler,
        parser: ParserFactory,
    ) -> Command:
        """Create a command from its space-delimited public PATH."""
        return cls(tuple(path.split()), description, handler, parser)

    @property
    def prog(self) -> str:
        """Return the complete program name shown by this leaf."""
        return "jjx " + " ".join(self.path)

    def run(self, arguments: Sequence[str]) -> int:
        """Run this command with its canonical program name."""
        return self.handler(arguments, prog=self.prog)


COMMANDS = (
    Command.define(
        "bookmark backup",
        "Preserve remote bookmark history locally",
        bookmark_backup.main,
        bookmark_backup.create_parser,
    ),
    Command.define(
        "bookmark current",
        "Print the nearest current bookmark",
        bookmark_queries.current_main,
        argparse.ArgumentParser,
    ),
    Command.define(
        "bookmark default",
        "Print the trunk bookmark",
        bookmark_queries.default_main,
        argparse.ArgumentParser,
    ),
    Command.define(
        "bookmark land",
        "Land a stack onto a bookmark, deleting bookmarks it passes",
        bookmark_land.main,
        bookmark_land.create_parser,
    ),
    Command.define(
        "bookmark nearest",
        "Query nearest matching bookmarks",
        bookmark_queries.nearest_main,
        bookmark_queries.create_nearest_parser,
    ),
    Command.define(
        "bookmark previous",
        "Print the previous stacked bookmark",
        bookmark_queries.previous_main,
        argparse.ArgumentParser,
    ),
    Command.define(
        "bookmark push",
        "Interactively push bookmarks",
        interactive.bookmark_push,
        interactive.create_push_completion_parser,
    ),
    Command.define(
        "bookmark rebase",
        "Interactively rebase bookmarks",
        interactive.bookmark_rebase,
        interactive.create_rebase_parser,
    ),
    Command.define(
        "bookmark select",
        "Interactively select bookmarks",
        interactive.bookmark_select,
        argparse.ArgumentParser,
    ),
    Command.define(
        "bookmark stacked",
        "List bookmarks from the current change to trunk",
        bookmark_queries.stacked_main,
        argparse.ArgumentParser,
    ),
    Command.define(
        "change select",
        "Interactively select a change",
        interactive.change_select,
        argparse.ArgumentParser,
    ),
    Command.define(
        "description format",
        "Format a revision description",
        description_format.main,
        description_format.create_parser,
    ),
    Command.define(
        "ensure",
        "Ensure a Git checkout has compatible jj state",
        ensure.main,
        ensure.create_parser,
    ),
    Command.define(
        "pull",
        "Fetch, then rebase unpushed work onto what it sits on",
        pull.main,
        pull.create_parser,
    ),
    Command.define(
        "workspace add",
        "Create a jj workspace and prepare it like a new Git worktree",
        workspace_add.main,
        workspace_add.create_completion_parser,
    ),
    Command.define(
        "workspace path",
        "Print where jjx workspace add puts a named workspace",
        workspace_add.path_main,
        workspace_add.create_path_parser,
    ),
    Command.define(
        "workspace remove",
        "Remove a jj workspace created by jj workspace add",
        workspace_remove.main,
        workspace_remove.create_parser,
    ),
    Command.define(
        "worktree select",
        "Interactively select a Git worktree",
        interactive.worktree_select,
        argparse.ArgumentParser,
    ),
)


def main(arguments: Sequence[str] | None = None) -> int:
    """Dispatch ARGUMENTS to a jjx leaf command and return its exit status."""
    argv = list(sys.argv[1:] if arguments is None else arguments)
    command, leaf_arguments = _resolve_command(argv)
    if command is None:
        return _show_help_or_error(argv)
    return command.run(leaf_arguments)


def _resolve_command(arguments: list[str]) -> tuple[Command | None, list[str]]:
    """Resolve the longest command path at the start of ARGUMENTS."""
    for command in sorted(COMMANDS, key=lambda item: len(item.path), reverse=True):
        path_length = len(command.path)
        if tuple(arguments[:path_length]) == command.path:
            return command, arguments[path_length:]
    return None, arguments


def _show_help_or_error(arguments: list[str]) -> int:
    """Print relevant command help, reporting unknown paths as usage errors."""
    if len(arguments) == 0 or arguments in (["-h"], ["--help"]):
        _print_help()
        return 0
    if len(arguments) in {1, 2} and arguments[-1] in {"-h", "--help"}:
        group = arguments[0]
        if any(command.path[0] == group for command in COMMANDS):
            _print_help(group)
            return 0
    if len(arguments) == 1 and any(
        command.path[0] == arguments[0] for command in COMMANDS
    ):
        _print_help(arguments[0])
        return 0

    print(f"jjx: unknown command: {' '.join(arguments)}", file=sys.stderr)
    _print_help(file=sys.stderr)
    return 2


def _print_help(group: str | None = None, *, file: TextIO | None = None) -> None:
    """Print root or group command help to FILE, defaulting to standard output."""
    output = sys.stdout if file is None else file
    if group is None:
        print("usage: jjx <command> [<args>]", file=output)
        print("\nAdditional commands for Jujutsu workflows.\n", file=output)
        print("commands:", file=output)
        for name in _groups():
            print(f"  {name:<12} {_group_description(name)}", file=output)
        print("\nRun 'jjx <command> --help' for more information.", file=output)
        return

    print(f"usage: jjx {group} <command> [<args>]", file=output)
    print(f"\n{group} commands:\n", file=output)
    for command in COMMANDS:
        if command.path[0] == group:
            print(
                f"  {' '.join(command.path[1:]):<12} {command.description}", file=output
            )


def _groups() -> list[str]:
    """Return the first word of every command path, sorted, each once."""
    return sorted({command.path[0] for command in COMMANDS})


def _group_description(group: str) -> str:
    """Describe GROUP as root help lists it: a direct command by its own description."""
    direct = _direct_command(group)
    return direct.description if direct is not None else f"Commands for {group}s"


def _direct_command(group: str) -> Command | None:
    """Return the command whose whole path is GROUP, if there is one."""
    return next((command for command in COMMANDS if command.path == (group,)), None)


def completion_parser() -> argparse.ArgumentParser:
    """Return a parser of the whole jjx command tree, with completion sources.

    argparse-completions calls this at build time to write the fish and zsh
    scripts; jjx dispatches commands itself and never builds this parser or
    imports argparse_completions when it runs. Groups and leaves are
    subcommands described as help lists them, and each leaf's arguments come
    from its own parser.
    """
    from argparse_completions import (
        Directories,
        Files,
        Lines,
        Values,
        argument,
        complete_with,
    )

    root = argparse.ArgumentParser(prog="jjx")
    groups = root.add_subparsers(dest="group", metavar="COMMAND")
    for group in _groups():
        direct = _direct_command(group)
        if direct is not None:
            _add_leaf(groups, direct)
            continue
        group_parser = groups.add_parser(group, help=_group_description(group))
        leaves = group_parser.add_subparsers(dest="command", metavar="COMMAND")
        for command in COMMANDS:
            if command.path[0] == group:
                _add_leaf(leaves, command)

    local_bookmarks = Lines(
        (
            "jj",
            "bookmark",
            "list",
            "--ignore-working-copy",
            "-T",
            'if(!remote && present, name ++ "\\n")',
        )
    )
    all_bookmarks = Lines(
        (
            "jj",
            "bookmark",
            "list",
            "--ignore-working-copy",
            "--all-remotes",
            "-T",
            'if(present, name ++ "\\n")',
        )
    )
    remotes = Lines(
        ("jj", "git", "remote", "list", "--ignore-working-copy"), first_word=True
    )
    revisions = Values({"@": "Current revision", "@-": "Parent revision"})

    for command, name in (
        ("bookmark nearest", "revset"),
        ("bookmark rebase", "destination"),
        ("bookmark land", "revset"),
        ("description format", "--revision"),
        ("workspace add", "--revision"),
    ):
        complete_with(argument(root, command, name), revisions, local_bookmarks)
    complete_with(argument(root, "bookmark land", "--onto"), local_bookmarks)
    complete_with(argument(root, "bookmark backup", "bookmark"), all_bookmarks)
    for command in ("bookmark push", "bookmark backup"):
        complete_with(argument(root, command, "--remote"), remotes)
    for command, name in (
        ("ensure", "path"),
        ("bookmark push", "--repository"),
        ("bookmark push", "--config-file"),
    ):
        complete_with(argument(root, command, name), Files())
    for command, name in (
        ("workspace add", "destination"),
        ("workspace remove", "path"),
    ):
        complete_with(argument(root, command, name), Directories())
    return root


def _add_leaf(
    subcommands: argparse._SubParsersAction[argparse.ArgumentParser],
    command: Command,
) -> None:
    """Add COMMAND as a subcommand taking the arguments of its own parser."""
    _ = subcommands.add_parser(
        command.path[-1],
        help=command.description,
        parents=[command.parser(command.prog)],
        add_help=False,
    )
