"""worktrees: reusable jj worktrees, each opened in terminal app sessions and spaces.

A worktree is a jj workspace of a registered repository, labelled
``REPO/NAME`` with REPO the name its repository is registered under and NAME
the jj workspace name (see ``worktrees.worktree``), kept and reused across
tasks or removed when done, and open in any number of terminal app surfaces.
Its folder keeps jjx's path-based layout under ``~/.worktrees``, is named
once, at creation, and keeps that name after a rename. Only repositories in
the registry, ``repositories.json`` (see ``worktrees.registry``), are
managed: ``new`` registers its repository under its folder name, ``repo add``
registers one under any name, ``repo rename`` renames one and relabels its
worktrees' sessions and spaces, ``repo remove`` unregisters one, and ``repo
list`` lists them. While only the old plain registry exists, every command
but ``repo migrate`` refuses; ``repo migrate`` converts it and relabels the
sessions and spaces still under path-based labels. ``new`` creates a
worktree under ``~/.worktrees`` without touching any app; ``open`` shows it
in the app it runs in, or the apps ``--app`` names, creating a surface where
it has none; and ``list`` lists every worktree with its state and where it is
open. ``rename`` renames a worktree's jj workspace and every surface it is
open in; the folder stays where it is. ``reset`` moves a worktree whose work
is safe onto a new change on trunk() and ``close`` closes every surface it is
open in; each leaves the other alone. ``remove`` deletes a worktree's folder
once it is open nowhere, no program runs in it, and its work is safe.
Refusals name the commands that clear them. Given no worktree, open, rename,
reset, close, and remove pick one in fzf. Surfaces, Rex sessions and Herdr
app spaces, are reached through ``worktrees.surfaces``.
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
from collections.abc import Callable, Iterable, Mapping, Sequence
from pathlib import Path
from typing import Protocol, cast

import argcomplete
from argcomplete.completers import SuppressCompleter

from worktrees.commands.close import close_worktree
from worktrees.commands.list import list_worktree_references, list_worktrees
from worktrees.commands.new import new_worktree
from worktrees.commands.open import open_in_apps
from worktrees.commands.remove import remove_worktree
from worktrees.commands.rename import rename_worktree
from worktrees.commands.repo import (
    add_repository,
    list_repositories,
    migrate_registry,
    remove_repository,
    rename_repository,
)
from worktrees.commands.reset import reset_worktree
from worktrees.listing import registered_inventory, worktree_references
from worktrees.messages import PROGRAM, joined
from worktrees.picker import PickerUnavailableError, pick_worktree
from worktrees.registry import registered_repositories
from worktrees.surfaces import SurfaceDriver, SurfaceError, all_drivers
from worktrees.worktree import (
    TRUNK,
    Repository,
    Worktree,
    WorktreeError,
    check_worktree_name,
    resolve_worktree,
)


def main(argv: Sequence[str] | None = None) -> int:
    """Run the worktrees command line; return its exit status."""
    parser, command_parsers = _parser()
    # When a shell's argcomplete script runs this for completion, it prints the
    # candidates and exits here. Options are offered only once a word starts
    # with -, and values with no completer of their own, such as a new name,
    # are the user's to choose, so they get no candidates.
    argcomplete.autocomplete(
        parser, always_complete_options=False, default_completer=SuppressCompleter()
    )
    arguments = parser.parse_args(argv)
    drivers = all_drivers()
    cwd = Path.cwd()
    try:
        is_migrate: bool = (
            arguments.command == "repo" and arguments.repo_command == "migrate"
        )
        # Loaded first, so a registry in the old format or breaking its rules
        # fails every other command alike.
        registered = [] if is_migrate else registered_repositories()
        match arguments.command:
            case "new":
                print(
                    new_worktree(
                        arguments.name, arguments.base, cwd, drivers, registered
                    ).path
                )
            case "open":
                if (
                    worktree := _given_or_picked_worktree(
                        arguments, cwd, drivers, registered
                    )
                ) is not None:
                    apps = _chosen_apps(
                        arguments.apps, drivers, default=lambda: [_caller_app(drivers)]
                    )
                    open_in_apps(worktree, apps)
                    print(worktree.path)
            case "rename":
                # NEW is checked before the picker opens, so a bad NEW never
                # asks for a worktree.
                check_worktree_name(arguments.new_name)
                if (
                    worktree := _given_or_picked_worktree(
                        arguments, cwd, drivers, registered
                    )
                ) is not None:
                    rename_worktree(worktree, arguments.new_name, drivers)
            case "list" if arguments.names:
                list_worktree_references(cwd, registered)
            case "list":
                list_worktrees(drivers, cwd, registered, as_json=arguments.json)
            case "reset":
                if (
                    worktree := _given_or_picked_worktree(
                        arguments, cwd, drivers, registered
                    )
                ) is not None:
                    reset_worktree(worktree, dry_run=arguments.dry_run)
            case "close":
                if (
                    worktree := _given_or_picked_worktree(
                        arguments, cwd, drivers, registered
                    )
                ) is not None:
                    apps = _chosen_apps(
                        arguments.apps, drivers, default=lambda: drivers
                    )
                    close_worktree(worktree, apps, dry_run=arguments.dry_run)
            case "remove":
                if (
                    worktree := _given_or_picked_worktree(
                        arguments, cwd, drivers, registered
                    )
                ) is not None:
                    remove_worktree(
                        worktree, drivers, cwd=cwd, dry_run=arguments.dry_run
                    )
            case "repo":
                match arguments.repo_command:
                    case "add":
                        add_repository(arguments.path, arguments.name, cwd, drivers)
                    case "rename":
                        rename_repository(
                            arguments.repository,
                            arguments.new_name,
                            drivers,
                            registered,
                        )
                    case "remove":
                        remove_repository(
                            arguments.repository, cwd, drivers, registered
                        )
                    case "list":
                        list_repositories(registered, names_only=arguments.names)
                    case "migrate":
                        migrate_registry(drivers, dry_run=arguments.dry_run)
                    case _:
                        raise AssertionError(
                            f"unhandled repo command {arguments.repo_command}"
                        )
            case _:
                raise AssertionError(f"unhandled command {arguments.command}")
    except PickerUnavailableError as error:
        # Without fzf the command still works given a WORKTREE, so show how.
        print(f"{PROGRAM}: {error}; give a WORKTREE instead\n", file=sys.stderr)
        print(command_parsers[arguments.command].format_help(), end="", file=sys.stderr)
        return USAGE_ERROR
    except (WorktreeError, SurfaceError) as error:
        print(f"{PROGRAM}: {error}", file=sys.stderr)
        return 1
    return 0


def _given_or_picked_worktree(
    arguments: argparse.Namespace,
    cwd: Path,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> Worktree | None:
    """Return the worktree the command's WORKTREE argument names, or one picked in fzf.

    WORKTREE names a worktree of a REGISTERED repository; without it, the
    worktree is picked in fzf. None means the picker closed without a pick, and
    the command does nothing.
    """
    inventory = registered_inventory(registered)
    if arguments.worktree is not None:
        return resolve_worktree(arguments.worktree, cwd, inventory, registered)
    return pick_worktree(drivers, cwd, inventory, registered, command=arguments.command)


def _chosen_apps(
    app_ids: Sequence[str] | None,
    drivers: Sequence[SurfaceDriver],
    *,
    default: Callable[[], Sequence[SurfaceDriver]],
) -> list[SurfaceDriver]:
    """Return the drivers for the apps ``--app`` named (APP_IDS), in DRIVERS order.

    When ``--app`` was not given, it returns DEFAULT's.
    """
    if app_ids is None:
        return list(default())
    return [driver for driver in drivers if driver.app_id in app_ids]


def _caller_app(drivers: Sequence[SurfaceDriver]) -> SurfaceDriver:
    """Return the driver for the terminal app this process runs in.

    This is the app open acts in without ``--app``.

    Raises WorktreeError, naming the ``--app`` values, when it runs in none of
    them or in more than one.
    """
    hosts = [driver for driver in drivers if driver.hosts_caller()]
    if len(hosts) == 1:
        return hosts[0]
    choices = ", ".join(driver.app_id for driver in drivers)
    if len(hosts) == 0:
        apps = joined([driver.app_name for driver in drivers], "or")
        raise WorktreeError(
            f"not running in {apps}; choose an app with --app ({choices})"
        )
    names = " and ".join(driver.app_name for driver in hosts)
    raise WorktreeError(f"running in both {names}; choose one with --app ({choices})")


# The exit status argparse uses for a command line it cannot act on.
USAGE_ERROR = 2


def _parser() -> tuple[argparse.ArgumentParser, dict[str, argparse.ArgumentParser]]:
    """Return the command-line parser and each command's own parser, by command name."""
    drivers = all_drivers()
    # Help names the apps the commands look in, so it never claims an app they
    # cannot see.
    apps = joined([driver.app_name for driver in drivers], "or")
    app_surfaces = [
        f"{driver.app_name} {driver.surface_noun}" for driver in drivers
    ]  # such as "Rex session"
    plural_app_surfaces = joined(
        [f"{app_surface}s" for app_surface in app_surfaces], "and"
    )
    plural_surface_nouns = joined(
        [f"{driver.surface_noun}s" for driver in drivers], "or"
    )  # such as "sessions"
    parser = argparse.ArgumentParser(
        prog=PROGRAM,
        description=(
            f"Reusable jj worktrees, opened in {plural_app_surfaces}. Only the worktrees of registered "
            + "repositories are managed, wherever their folders are: new registers its repository under its "
            + "folder name, and repo add registers others. A worktree's label is REPO/NAME, REPO being its "
            + "repository's registered name. The registry is $XDG_CONFIG_HOME/worktrees/repositories.json "
            + '(~/.config when unset), shaped {"repositories": {"REPO": {"path": "~/main/checkout"}}}; '
            + "repo migrate converts the old registry, $XDG_CONFIG_HOME/worktrees/repositories."
        ),
    )
    commands = parser.add_subparsers(dest="command", required=True)
    app_ids = [driver.app_id for driver in drivers]
    app_choices = ", ".join(app_ids)
    worktree_help = "NAME in the current repository, or REPO/NAME as worktrees list shows it; omit to pick with fzf"

    new = commands.add_parser(
        "new",
        help="create a worktree in the current repository, registering the repository if it is not",
    )
    _ = new.add_argument(
        "name", metavar="NAME", help="the worktree's name, one path component"
    )
    _complete_with(
        new.add_argument(
            "--base",
            default=TRUNK,
            metavar="REV",
            help=f"revision to start on (default: {TRUNK})",
        ),
        _complete_revisions,
    )

    open_ = commands.add_parser(
        "open",
        help=f"show a worktree in {apps}, creating its {joined(app_surfaces, 'or')} there if needed",
    )
    _complete_with(
        open_.add_argument(
            "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
        ),
        _complete_worktrees,
    )
    _ = open_.add_argument(
        "--app",
        action="append",
        dest="apps",
        choices=app_ids,
        metavar="APP",
        help=f"show it in APP; repeat for several (default: the app this runs in; {app_choices})",
    )

    rename_help = (
        f"rename a worktree and every {joined(app_surfaces, 'and')} it is open in; "
        + "its folder keeps its path and its name"
    )
    rename = commands.add_parser(
        "rename",
        help=rename_help,
        description=f"{rename_help[0].upper()}{rename_help[1:]}.",
    )
    _complete_with(
        rename.add_argument("worktree", nargs="?", metavar="OLD", help=worktree_help),
        _complete_old_worktree,
    )
    _ = rename.add_argument(
        "new_name",
        metavar="NEW",
        help="its new name, one path component that does not start with -; the repository stays the same",
    )

    list_ = commands.add_parser(
        "list",
        help="list every registered repository's worktrees with their state, where they are open, and their task",
    )
    list_format = list_.add_mutually_exclusive_group()
    _ = list_format.add_argument(
        "--json",
        action="store_true",
        help='print a JSON array instead of a table; each worktree\'s "open" lists an {"app", "id"} object per '
        + f"{joined(app_surfaces, 'or')} it is open in, [] when none",
    )
    _ = list_format.add_argument(
        "--names",
        action="store_true",
        help="print only the WORKTREE arguments open, rename, reset, close, and remove accept, one per line, without reading worktree state or the app",
    )

    reset = commands.add_parser(
        "reset",
        help=f"move a worktree without unsaved work onto a new change on trunk(); its {plural_app_surfaces} stay",
    )
    _complete_with(
        reset.add_argument(
            "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
        ),
        _complete_worktrees,
    )
    _ = reset.add_argument(
        "--dry-run", action="store_true", help="say what reset would do, and do nothing"
    )

    close = commands.add_parser(
        "close",
        help=f"close every {joined(app_surfaces, 'and')} a worktree is open in; its work stays",
    )
    _complete_with(
        close.add_argument(
            "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
        ),
        _complete_worktrees,
    )
    _ = close.add_argument(
        "--app",
        action="append",
        dest="apps",
        choices=app_ids,
        metavar="APP",
        help=f"close only APP's {plural_surface_nouns}; repeat for several (default: every app; {app_choices})",
    )
    _ = close.add_argument(
        "--dry-run",
        action="store_true",
        help="say what close would close, and do nothing",
    )

    remove = commands.add_parser(
        "remove",
        help=f"delete a worktree's folder; refuses while it is open in {apps}, programs run in it, or it has unsaved work",
    )
    _complete_with(
        remove.add_argument(
            "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
        ),
        _complete_worktrees,
    )
    _ = remove.add_argument(
        "--dry-run",
        action="store_true",
        help="check that remove would succeed and say what it would delete",
    )

    repo = commands.add_parser(
        "repo",
        help="register, rename, unregister, or list the repositories whose worktrees are managed, or convert the old registry",
    )
    repo_commands = repo.add_subparsers(
        dest="repo_command", required=True, metavar="COMMAND"
    )
    repo_add_help = "register a repository under a name, so its worktrees are managed"
    repo_add = repo_commands.add_parser(
        "add",
        help=repo_add_help,
        description=(
            f"{repo_add_help[0].upper()}{repo_add_help[1:]}; its worktrees are labelled NAME/<worktree name>. "
            + "When NAME is registered for a folder that no longer exists, that entry moves to this repository, "
            + "keeping its name, its labels, and its other fields; jj's and Git's links between the checkouts are not repaired."
        ),
    )
    _complete_with(
        repo_add.add_argument(
            "path",
            nargs="?",
            metavar="PATH",
            help="its main checkout, one of its worktrees, or a folder inside either (default: the current directory)",
        ),
        _complete_directories,
    )
    _ = repo_add.add_argument(
        "--name",
        metavar="NAME",
        help="the name to register it under, one path component that does not start with - "
        + "(default: its main checkout's folder name); a NAME whose folder no longer exists moves to it",
    )
    repo_rename_help = f"rename a registered repository and relabel its worktrees' {plural_app_surfaces}"
    repo_rename = repo_commands.add_parser(
        "rename",
        help=repo_rename_help,
        description=(
            f"{repo_rename_help[0].upper()}{repo_rename_help[1:]} from OLD/<worktree name> to NEW/<worktree name>, "
            + "in place. The registry entry keeps its place, its path, and its other fields; no folder moves."
        ),
    )
    _complete_with(
        repo_rename.add_argument(
            "repository",
            metavar="OLD",
            help="the repository's registered name, as worktrees repo list --names prints it",
        ),
        _complete_repositories,
    )
    _ = repo_rename.add_argument(
        "new_name",
        metavar="NEW",
        help="its new name, one path component that does not start with -",
    )
    repo_remove = repo_commands.add_parser(
        "remove",
        help=f"unregister a repository; its worktrees and their {plural_app_surfaces} stay, unmanaged",
    )
    _complete_with(
        repo_remove.add_argument(
            "repository",
            nargs="?",
            metavar="REPOSITORY",
            help="its name, its main checkout as repo list prints it, or a folder in the repository (default: the current directory)",
        ),
        _complete_repositories,
    )
    repo_list = repo_commands.add_parser(
        "list", help="print each registered repository's name and main checkout"
    )
    _ = repo_list.add_argument(
        "--names", action="store_true", help="print only the names, one per line"
    )
    migrate_help = (
        "convert the old registry to repositories.json, and relabel sessions and spaces from path-based labels "
        + "to repository names"
    )
    repo_migrate = repo_commands.add_parser(
        "migrate",
        help=migrate_help,
        description=(
            f"{migrate_help[0].upper()}{migrate_help[1:]}. While repositories.json does not exist, the old "
            + "registry's repositories are registered in order, each named after its folder, or "
            + "<parent folder>-<folder> when an earlier one took that name; the old file is left as it is and no "
            + "longer read. Then every "
            + joined(app_surfaces, "and")
            + " under a registered worktree's path-based label, such as projects/x/fix for ~/projects/x, is "
            + "relabelled to its label, such as x/fix, in place; on later runs a path-based label that another "
            + "worktree now has is left to it and reported. An app that cannot be checked is named; run migrate "
            + "again to relabel there."
        ),
    )
    _ = repo_migrate.add_argument(
        "--dry-run",
        action="store_true",
        help="say what migrate would register and relabel, and do nothing",
    )
    return parser, dict(commands.choices)


# What argcomplete accepts as a completer: a callable, such as one from
# argcomplete.completers, returning candidates or candidates mapped to the
# descriptions shells show beside them.
Completer = Callable[..., Iterable[str] | Mapping[str, str]]


class _CompletableAction(Protocol):
    """An argparse action as argcomplete reads it: with a ``completer`` attribute.

    argparse does not declare the attribute; argcomplete reads it from each
    action it completes.
    """

    completer: Completer


def _complete_with(action: argparse.Action, completer: Completer) -> None:
    """Have shell completion offer COMPLETER's candidates for ACTION's value."""
    cast(_CompletableAction, action).completer = completer


def _complete_worktrees(action: argparse.Action, **_: object) -> dict[str, str]:
    """Offer the WORKTREE arguments ``list --names`` prints, described by ACTION's help.

    Failures, such as an unreadable registry, raise: argcomplete then offers
    nothing, and ``_ARC_DEBUG=1`` shows why.
    """
    return _described_by_help(
        worktree_references(Path.cwd(), registered_repositories()), action
    )


def _complete_old_worktree(
    action: argparse.Action, parsed_args: argparse.Namespace, **_: object
) -> dict[str, str]:
    """Offer rename's OLD only until a word is given.

    argparse gives a lone word to NEW, since OLD is optional, so after one word
    the word being typed is NEW, the user's own name, and nothing is offered.
    """
    if parsed_args.new_name is not None:
        return {}
    return _complete_worktrees(action=action)


def _complete_repositories(action: argparse.Action, **_: object) -> dict[str, str]:
    """Offer the registered repositories' names, described by ACTION's help."""
    return _described_by_help(
        (repository.name for repository in registered_repositories()), action
    )


def _complete_revisions(action: argparse.Action, **_: object) -> dict[str, str]:
    """Offer ``--base`` revisions: trunk(), @, and @-, then local bookmarks.

    The bookmarks are the current repository's local ones, described by
    ACTION's help. Outside a jj repository, or when jj fails, only the first
    three are offered.
    """
    revisions = {TRUNK: "Trunk", "@": "Current revision", "@-": "Parent revision"}
    result = subprocess.run(
        [
            "jj",
            "bookmark",
            "list",
            "--ignore-working-copy",
            "-T",
            'if(!remote && present, name ++ "\\n")',
        ],
        check=False,
        capture_output=True,
        text=True,
    )
    if result.returncode == 0:
        revisions |= _described_by_help(result.stdout.splitlines(), action)
    return revisions


def _described_by_help(
    candidates: Iterable[str], action: argparse.Action
) -> dict[str, str]:
    """Map each of CANDIDATES to ACTION's help.

    The help is the description shells show beside each candidate.
    """
    description = "" if action.help is None else action.help
    return dict.fromkeys(candidates, description)


def _complete_directories(
    prefix: str, action: argparse.Action, **_: object
) -> dict[str, str]:
    """Offer the directories whose path starts with PREFIX.

    Each candidate ends in / and is described by ACTION's help.

    As in fish's and default zsh's directory completion, candidates come
    sorted by name, and hidden directories, whose names start with ``.``, are
    offered only when the typed name starts with ``.`` too; zsh with the
    globdots option, as this repository configures it, offers them without
    the dot. A leading ``~`` or ``~user`` is expanded to find them and kept in
    each candidate; argcomplete's DirectoriesCompleter looks for a folder
    literally named ``~`` instead. A folder that cannot be listed, such as one
    still being typed, offers nothing.
    """
    typed_folder, partial_name = os.path.split(prefix)
    folder = "." if typed_folder == "" else os.path.expanduser(typed_folder)
    try:
        names = os.listdir(folder)
    except OSError:
        return {}
    offers_hidden = partial_name.startswith(".")
    directories = (
        os.path.join(typed_folder, name) + "/"
        for name in sorted(names)
        if name.startswith(partial_name)
        and (offers_hidden or not name.startswith("."))
        and os.path.isdir(os.path.join(folder, name))
    )
    return _described_by_help(directories, action)
