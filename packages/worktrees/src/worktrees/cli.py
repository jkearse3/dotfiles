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
import json
import os
import shlex
import subprocess
import sys
from collections.abc import Callable, Iterable, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Protocol, cast

import argcomplete
from argcomplete.completers import SuppressCompleter

from worktrees.processes import Process, processes_working_in
from worktrees.registry import (
    editing_registry,
    old_registry_path,
    read_old_registry,
    registered_repositories,
    registry_path,
    write_converted_registry,
)
from worktrees.surfaces import (
    LabelLimitBreach,
    NoWindowError,
    Surface,
    SurfaceDriver,
    SurfaceError,
    all_drivers,
    label_limit_breach,
)
from worktrees.worktree import (
    TRUNK,
    Inventory,
    Repository,
    RepositoryNotFoundError,
    Revision,
    UnreadableRepository,
    UnregisteredRepositoryError,
    Worktree,
    WorktreeError,
    check_name_unused,
    check_worktree_name,
    create_worktree,
    delete_checkout,
    discover_worktrees,
    display_path,
    follows_name_rule,
    main_checkout,
    path_based_repository_label,
    read_status,
    registered_repository_at,
    rename_workspace,
    repository_worktrees,
    resolve_worktree,
    start_on_trunk,
)

PROGRAM = "worktrees"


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
        # Loaded first, so a registry in the old format or breaking its rules fails every other command alike.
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
                # NEW is checked before the picker opens, so a bad NEW never asks for a worktree.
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
    """Return the worktree of a REGISTERED repository the command's WORKTREE argument names, or, without one, the worktree picked in fzf.

    None means the picker closed without a pick, and the command does nothing.
    """
    inventory = _inventory(registered)
    if arguments.worktree is not None:
        return resolve_worktree(arguments.worktree, cwd, inventory, registered)
    return pick_worktree(drivers, cwd, inventory, registered, command=arguments.command)


def _inventory(registered: Sequence[Repository]) -> Inventory:
    """Return the worktrees of the REGISTERED repositories, warning on stderr about each that cannot be read."""
    inventory = discover_worktrees(registered)
    for unreadable in inventory.unreadable:
        print(_unreadable_warning(unreadable), file=sys.stderr)
    return inventory


def _unreadable_warning(unreadable: UnreadableRepository) -> str:
    """Say that UNREADABLE's repository is skipped, and why, with the command that unregisters it."""
    repository = unreadable.repository
    return (
        f"{PROGRAM}: warning: skipping registered repository {display_path(repository.checkout)}: "
        + f"{unreadable.reason}; unregister it with: worktrees repo remove {shlex.quote(repository.name)}"
    )


def _note_if_unregistered(cwd: Path, registered: Sequence[Repository]) -> None:
    """Say on stderr when CWD is in a repository that is not registered, whose worktrees are then missing from a listing."""
    try:
        checkout = main_checkout(cwd)
    except WorktreeError:
        return
    if registered_repository_at(checkout, registered) is None:
        print(f"{PROGRAM}: {UnregisteredRepositoryError(checkout)}", file=sys.stderr)


def _chosen_apps(
    app_ids: Sequence[str] | None,
    drivers: Sequence[SurfaceDriver],
    *,
    default: Callable[[], Sequence[SurfaceDriver]],
) -> list[SurfaceDriver]:
    """Return the drivers for the apps ``--app`` named (APP_IDS), in DRIVERS order, or DEFAULT's when it was not given."""
    if app_ids is None:
        return list(default())
    return [driver for driver in drivers if driver.app_id in app_ids]


def _caller_app(drivers: Sequence[SurfaceDriver]) -> SurfaceDriver:
    """Return the driver for the terminal app this process runs in, which open acts in without ``--app``.

    Raises WorktreeError, naming the ``--app`` values, when it runs in none of
    them or in more than one.
    """
    hosts = [driver for driver in drivers if driver.hosts_caller()]
    if len(hosts) == 1:
        return hosts[0]
    choices = ", ".join(driver.app_id for driver in drivers)
    if len(hosts) == 0:
        apps = _joined([driver.app_name for driver in drivers], "or")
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
    # Help names the apps the commands look in, so it never claims an app they cannot see.
    apps = _joined([driver.app_name for driver in drivers], "or")
    app_surfaces = [
        f"{driver.app_name} {driver.surface_noun}" for driver in drivers
    ]  # such as "Rex session"
    plural_app_surfaces = _joined(
        [f"{app_surface}s" for app_surface in app_surfaces], "and"
    )
    plural_surface_nouns = _joined(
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
        help=f"show a worktree in {apps}, creating its {_joined(app_surfaces, 'or')} there if needed",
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
        f"rename a worktree and every {_joined(app_surfaces, 'and')} it is open in; "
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
        + f"{_joined(app_surfaces, 'or')} it is open in, [] when none",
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
        help=f"close every {_joined(app_surfaces, 'and')} a worktree is open in; its work stays",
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
            + _joined(app_surfaces, "and")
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
    """Offer ``--base`` revisions: trunk(), @, and @-, then the current repository's local bookmarks.

    The bookmarks are described by ACTION's help. Outside a jj repository, or
    when jj fails, only the first three are offered.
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
    """Map each of CANDIDATES to ACTION's help, the description shells show beside it."""
    description = "" if action.help is None else action.help
    return dict.fromkeys(candidates, description)


def _complete_directories(
    prefix: str, action: argparse.Action, **_: object
) -> dict[str, str]:
    """Offer the directories whose path starts with PREFIX, each ending in / and described by ACTION's help.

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


def _joined(words: Sequence[str], conjunction: str) -> str:
    """Join WORDS as an English list ending in CONJUNCTION: ``A``, ``A or B``, ``A, B, or C``."""
    if len(words) <= 2:
        return f" {conjunction} ".join(words)
    return f"{', '.join(words[:-1])}, {conjunction} {words[-1]}"


def new_worktree(
    name: str,
    base: str,
    cwd: Path,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> Worktree:
    """Create worktree NAME of the repository CWD is in, on BASE, as create_worktree does.

    A repository not in REGISTERED is registered first under its folder name,
    by register_repository's rules, saying so on stderr, so the new worktree
    is managed. Raises WorktreeError, before registering or creating anything,
    when CWD is outside a jj repository or the worktree's label, under the
    name its repository is registered under, is longer than one of DRIVERS'
    apps accepts; when registering refuses, creating nothing; and when
    create_worktree refuses.
    """
    check_worktree_name(name)
    try:
        checkout = main_checkout(cwd)
    except RepositoryNotFoundError as error:
        raise WorktreeError(
            f"{error}; run worktrees new inside the repository the worktree belongs to"
        ) from None
    repository = registered_repository_at(checkout, registered)

    if repository is None:
        # new takes no --name, so a refusal's repo add command is followed by this new again.
        def suggested_add(repository_name: str) -> str:
            return f"worktrees repo add --name {repository_name}; then run: worktrees new {shlex.quote(name)}"

        repository, report = register_repository(
            checkout, None, drivers, suggested_add=suggested_add, new_worktree_name=name
        )
        print(report, file=sys.stderr)
    else:
        check_label_fits(repository.name, name, drivers)
    return create_worktree(name, base, cwd, repository)


def check_label_fits(
    repository_name: str, name: str, drivers: Sequence[SurfaceDriver]
) -> None:
    """Raise WorktreeError when label ``REPOSITORY_NAME/NAME`` is longer than one of DRIVERS' apps accepts.

    The message says how many UTF-8 bytes NAME may have. new and rename run
    it before changing anything.
    """
    breach = label_limit_breach(f"{repository_name}/{name}", drivers)
    if breach is None:
        return
    raise WorktreeError(_label_limit_message(breach, repository_name, renaming=None))


def _label_limit_message(
    breach: LabelLimitBreach, repository_name: str, *, renaming: str | None
) -> str:
    """Say that BREACH's label is too long, and how many UTF-8 bytes a worktree NAME of repository REPOSITORY_NAME may have.

    RENAMING is the label of the existing worktree to suggest renaming, or
    None for a NAME not yet given to one. When REPOSITORY_NAME alone fills
    the limit, no NAME fits, and the message says so instead.
    """
    room = breach.max_label_bytes - len(f"{repository_name}/".encode())
    if room < 1:
        return f"{breach}, and {repository_name}/ alone leaves no room for a name"
    if renaming is None:
        return f"{breach}, so give a name of at most {room} bytes"
    return f"{breach}, so give it a name of at most {room} bytes with: worktrees rename {renaming} NEW"


def open_in_apps(worktree: Worktree, apps: Sequence[SurfaceDriver]) -> None:
    """Show WORKTREE in each of APPS, creating a surface there where it has none.

    Where WORKTREE has several surfaces in an app, the first the app lists is
    shown. Showing selects the surface in the app's window on this machine;
    it never brings the app to the front. Every app is listed before any
    surface is created, and WorktreeError is raised, creating nothing, when
    WORKTREE's label is longer than an app it would create a surface in
    accepts.
    """
    listed = [
        (driver, driver.surfaces_of([worktree]).get(worktree.label, []))
        for driver in apps
    ]
    breach = label_limit_breach(
        worktree.label, [driver for driver, surfaces in listed if len(surfaces) == 0]
    )
    if breach is not None:
        raise WorktreeError(
            _label_limit_message(
                breach, worktree.repository_name, renaming=worktree.label
            )
        )

    for driver, surfaces in listed:
        if len(surfaces) > 0:
            surface = surfaces[0]
        else:
            surface = driver.create(worktree)
            print(
                f"Created {driver.app_name} {driver.surface_noun} {worktree.label}",
                file=sys.stderr,
            )

        if not driver.focus(surface):
            print(
                f"No {driver.app_name} app on this machine to show {driver.surface_noun} {worktree.label} in",
                file=sys.stderr,
            )


def list_worktree_references(cwd: Path, registered: Sequence[Repository]) -> None:
    """Print worktree_references' WORKTREE arguments, one per line, for scripts."""
    for reference in worktree_references(cwd, registered):
        print(reference)


def worktree_references(cwd: Path, registered: Sequence[Repository]) -> list[str]:
    """Return every WORKTREE argument open, rename, reset, close, and remove accept, for shell completion.

    Inside a REGISTERED repository, the bare NAMEs of its worktrees come
    first; every registered repository's worktree's ``REPO/NAME`` follows.
    Each repository costs one jj call, and the current directory one more; no
    worktree's state is read and the app is not asked, so this stays fast
    enough to run on every completion request.
    """
    worktrees = _inventory(registered).worktrees
    try:
        repository = registered_repository_at(main_checkout(cwd), registered)
    except WorktreeError:
        repository = None
    prefix = None if repository is None else f"{repository.name}/"

    references: list[str] = []
    if prefix is not None:
        for worktree in worktrees:
            name = worktree.label.removeprefix(prefix)
            if name != worktree.label and "/" not in name:
                references.append(name)
    references.extend(worktree.label for worktree in worktrees)
    return references


@dataclass(frozen=True)
class OpenSurface:
    """A surface a worktree is open in, with the driver for its app."""

    driver: SurfaceDriver
    surface: Surface


def open_surfaces(
    worktree: Worktree, drivers: Sequence[SurfaceDriver]
) -> list[OpenSurface]:
    """Return every surface WORKTREE is open in, app by app in DRIVERS order. Raises SurfaceError when an app fails."""
    return [
        OpenSurface(driver=driver, surface=surface)
        for driver in drivers
        for surface in driver.surfaces_of([worktree]).get(worktree.label, [])
    ]


@dataclass(frozen=True)
class WorktreeRow:
    """One worktree as list shows it."""

    worktree: Worktree
    # free, busy, or error when jj could not read the worktree.
    state: str
    task: str
    error: str | None
    surfaces: tuple[OpenSurface, ...]


def surfaces_by_label(
    drivers: Sequence[SurfaceDriver], worktrees: Sequence[Worktree]
) -> dict[str, list[OpenSurface]]:
    """Return the surfaces each of WORKTREES is open in, by label, app by app in DRIVERS order.

    A worktree open nowhere has no entry. An app that fails leaves its
    surfaces out, with a warning, rather than failing the caller.
    """
    surfaces: dict[str, list[OpenSurface]] = {}
    for driver in drivers:
        try:
            found = driver.surfaces_of(worktrees)
        except SurfaceError as error:
            print(
                f"{PROGRAM}: warning: {driver.app_name} {driver.surface_noun}s unknown: {error}",
                file=sys.stderr,
            )
            continue
        for label, app_surfaces in found.items():
            surfaces.setdefault(label, []).extend(
                OpenSurface(driver=driver, surface=surface) for surface in app_surfaces
            )
    return surfaces


def collect_rows(
    drivers: Sequence[SurfaceDriver], worktrees: Sequence[Worktree]
) -> list[WorktreeRow]:
    """Return each of WORKTREES' rows, in order.

    An app that fails leaves its surfaces out, with a warning, rather than
    failing the listing.
    """
    surfaces = surfaces_by_label(drivers, worktrees)
    rows: list[WorktreeRow] = []
    for worktree in worktrees:
        try:
            status = read_status(worktree)
        except WorktreeError as error:
            state, task, message = "error", "", str(error)
        else:
            state, task, message = (
                ("free" if status.is_free else "busy"),
                status.task,
                None,
            )
        rows.append(
            WorktreeRow(
                worktree=worktree,
                state=state,
                task=task,
                error=message,
                surfaces=tuple(surfaces.get(worktree.label, [])),
            )
        )
    return rows


def list_worktrees(
    drivers: Sequence[SurfaceDriver],
    cwd: Path,
    registered: Sequence[Repository],
    *,
    as_json: bool,
) -> None:
    """Print every REGISTERED repository's worktrees as a table, or as a JSON array of objects with AS_JSON.

    Each object's ``open`` lists where the worktree is open, as the app's key
    and its ID for the surface; an empty list means it is open nowhere. When
    CWD is in a repository that is not registered, stderr says so.
    """
    rows = collect_rows(drivers, _inventory(registered).worktrees)
    _note_if_unregistered(cwd, registered)
    if as_json:
        records = [
            {
                "label": row.worktree.label,
                "path": str(row.worktree.path),
                "state": row.state,
                "task": row.task,
                "error": row.error,
                "open": [
                    {"app": entry.driver.app_id, "id": entry.surface.id}
                    for entry in row.surfaces
                ],
            }
            for row in rows
        ]
        print(json.dumps(records, indent=2))
        return

    if len(rows) == 0:
        print("No worktrees; create one with: worktrees new NAME", file=sys.stderr)
        return
    for line in _table(rows):
        print(line)


def _table(rows: Sequence[WorktreeRow]) -> list[str]:
    """Format ROWS as aligned lines under a header line."""
    cells = [("WORKTREE", "STATE", "OPEN", "TASK")]
    for row in rows:
        apps = [
            driver.app_name if count == 1 else f"{driver.app_name} ({count})"
            for driver, count in _per_app(row.surfaces)
        ]
        task = row.error if row.error is not None else row.task
        cells.append(
            (
                row.worktree.label,
                row.state,
                ", ".join(apps) if len(apps) > 0 else "-",
                task,
            )
        )
    widths = [max(len(cell[column]) for cell in cells) for column in range(3)]
    return [
        (
            "  ".join(cell.ljust(width) for cell, width in zip(cell_row[:3], widths))
            + "  "
            + cell_row[3]
        ).rstrip()
        for cell_row in cells
    ]


class PickerUnavailableError(WorktreeError):
    """fzf, which picks a worktree when none is given, could not be started."""


# fzf's exit statuses when the user closes it without choosing: no line matched
# the query, or the user pressed Esc or ctrl-c.
FZF_NO_MATCH = 1
FZF_INTERRUPTED = 130


def pick_worktree(
    drivers: Sequence[SurfaceDriver],
    cwd: Path,
    inventory: Inventory,
    registered: Sequence[Repository],
    *,
    command: str,
) -> Worktree | None:
    """Ask in fzf which worktree COMMAND, such as open, should act on; return None when the user picks none.

    Every worktree in INVENTORY is offered, including ones COMMAND would
    refuse, so picking one shows why rather than leaving it missing from the
    list. The worktree CWD is in, if any, is listed first, where fzf's cursor
    starts, so Enter picks it; the rest follow by label. When CWD is in a
    repository not in REGISTERED, stderr says so.

    fzf is $WORKTREES_FZF_PATH, else fzf on PATH. Raises
    PickerUnavailableError when fzf cannot be started, and WorktreeError when
    there are no worktrees or fzf fails.
    """
    _note_if_unregistered(cwd, registered)
    rows = collect_rows(drivers, inventory.worktrees)
    if len(rows) == 0:
        raise WorktreeError("no worktrees; create one with: worktrees new NAME")
    rows.sort(key=lambda row: not cwd.is_relative_to(row.worktree.path.resolve()))

    # Each line carries its label, hidden by --with-nth, ahead of the table line shown.
    header, *lines = _table(rows)
    choices = "".join(
        f"{row.worktree.label}\t{line}\n" for row, line in zip(rows, lines)
    )
    fzf = os.environ.get("WORKTREES_FZF_PATH", "fzf")
    fzf_command = [
        fzf,
        "--delimiter=\t",
        "--with-nth=2..",
        f"--header={header}",
        f"--prompt={command.capitalize()} worktree> ",
    ]
    try:
        result = subprocess.run(
            fzf_command, input=choices, stdout=subprocess.PIPE, text=True, check=False
        )
    except OSError as error:
        raise PickerUnavailableError(
            f"no WORKTREE given, and fzf could not run to pick one: {error}"
        ) from error
    if result.returncode in (FZF_NO_MATCH, FZF_INTERRUPTED):
        return None
    if result.returncode != 0:
        raise WorktreeError(f"fzf exited with {result.returncode}")

    label = result.stdout.split("\t", 1)[0]
    return next(row.worktree for row in rows if row.worktree.label == label)


def reset_worktree(worktree: Worktree, *, dry_run: bool) -> None:
    """Move WORKTREE's working copy to a new empty change on trunk(), refusing while the worktree has unsaved work.

    Unsaved work is any revision between trunk() and the working copy that no
    bookmark keeps, other than an empty, undescribed working copy; uncommitted
    edits count, since reading the worktree snapshots them. Bookmarked revisions
    stay in the repository. The worktree's surface is left alone.
    """
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        raise _refusal("reset", worktree, [_unsaved_work_blocker(worktree, unsaved)])

    print(f"Reset {worktree.label}: move its working copy to a new change on {TRUNK}")
    if dry_run:
        print("Dry run; nothing changed.")
        return
    start_on_trunk(worktree)


def close_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], *, dry_run: bool
) -> None:
    """Close every surface WORKTREE is open in, in every app, ending the programs in them; its folder is left alone.

    A worktree open nowhere is already closed: that is reported, and is no
    failure. Every surface is listed before any closes, and one holding this
    process closes last, so the list is seen and the other surfaces close
    even when close runs inside one of them.
    """
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) == 0:
        apps = " or ".join(driver.app_name for driver in drivers)
        print(
            f"{worktree.label} is not open in {apps}; nothing to close", file=sys.stderr
        )
        return

    surfaces.sort(key=lambda entry: entry.driver.holds_caller(entry.surface))
    for entry in surfaces:
        print(f"Close {entry.driver.describe(entry.surface)}")
    if dry_run:
        print("Dry run; nothing changed.")
        return
    _ = sys.stdout.flush()
    for entry in surfaces:
        entry.driver.close(entry.surface)


def rename_worktree(
    worktree: Worktree, name: str, drivers: Sequence[SurfaceDriver]
) -> None:
    """Rename WORKTREE to ``REPO/NAME``: its jj workspace, then every surface it is open in, in every app in DRIVERS.

    NAME has passed check_worktree_name. The folder keeps its path and name.
    A new label longer than one app in DRIVERS accepts is refused first, even
    when NAME is WORKTREE's own name; otherwise NAME equal to WORKTREE's name
    changes nothing. Before anything changes, NAME is checked against the
    workspaces of WORKTREE's repository, as new checks it, and every app's
    surfaces are listed, so a refusal or an app that cannot be read leaves
    no surface under a label nothing matches. A surface already labelled
    ``REPO/NAME`` is left as it is and belongs to the worktree from then on.

    A surface that fails to rename after jj renamed the workspace does not
    stop the others; the summary is printed, and the WorktreeError raised
    gives each such surface's command to rename it by hand. The jj rename
    stands.
    """
    check_label_fits(worktree.repository_name, name, drivers)
    if name == worktree.name:
        print(f"{worktree.label} already has that name; nothing to rename")
        return
    repository = Repository(
        name=worktree.repository_name, checkout=main_checkout(worktree.path)
    )
    check_name_unused(name, worktree.path, repository)

    new_label = f"{worktree.repository_name}/{name}"
    to_rename: list[OpenSurface] = []
    adopted: list[OpenSurface] = []
    for driver in drivers:
        found = driver.surfaces_of(
            [worktree, Worktree(label=new_label, path=worktree.path)]
        )
        _check_surface_ids(
            driver, [*found.get(worktree.label, []), *found.get(new_label, [])]
        )
        to_rename.extend(
            OpenSurface(driver=driver, surface=surface)
            for surface in found.get(worktree.label, [])
        )
        adopted.extend(
            OpenSurface(driver=driver, surface=surface)
            for surface in found.get(new_label, [])
        )

    renamed = rename_workspace(worktree, name)
    done, failures = relabel_surfaces(
        [Relabel(entry=entry, label=renamed.label) for entry in to_rename]
    )

    print(
        _rename_summary(worktree, renamed, [relabel.entry for relabel in done], adopted)
    )
    if len(failures) > 0:
        _ = sys.stdout.flush()
        them = "it" if len(failures) == 1 else "them"
        kept = _joined(
            _surface_counts([relabel.entry for relabel, _ in failures]), "and"
        )
        raise WorktreeError(
            f"{kept} kept the label {worktree.label}, "
            + f"which no worktree has now; rename {them} by hand:\n"
            + _hand_relabel_lines(failures)
        )


def _check_surface_ids(driver: SurfaceDriver, surfaces: Sequence[Surface]) -> None:
    """Raise SurfaceError when one of SURFACES, as DRIVER's app listed them, has no ID to relabel it by."""
    for surface in surfaces:
        if surface.id == "":
            raise SurfaceError(
                f"{driver.app_name} listed a {driver.surface_noun} {surface.label} without an ID"
            )


@dataclass(frozen=True)
class Relabel:
    """A surface to give the label LABEL in place."""

    entry: OpenSurface
    label: str


def relabel_surfaces(
    relabels: Sequence[Relabel],
) -> tuple[list[Relabel], list[tuple[Relabel, SurfaceError]]]:
    """Give each surface in RELABELS its new label in place; return those relabelled and those that failed, with why.

    A failure does not stop the others.
    """
    done: list[Relabel] = []
    failures: list[tuple[Relabel, SurfaceError]] = []
    for relabel in relabels:
        try:
            relabel.entry.driver.rename(relabel.entry.surface, relabel.label)
        except SurfaceError as error:
            failures.append((relabel, error))
        else:
            done.append(relabel)
    return done, failures


def _hand_relabel_lines(failures: Sequence[tuple[Relabel, SurfaceError]]) -> str:
    """List each of FAILURES with why it failed and the command that relabels it by hand."""
    return "\n".join(
        f"- {relabel.entry.driver.app_name} {relabel.entry.driver.surface_noun} {relabel.entry.surface.id}: {error}\n"
        + f"  rename it with: {relabel.entry.driver.rename_command(relabel.entry.surface, relabel.label)}"
        for relabel, error in failures
    )


def _rename_summary(
    worktree: Worktree,
    renamed: Worktree,
    done: Sequence[OpenSurface],
    adopted: Sequence[OpenSurface],
) -> str:
    """Say that WORKTREE became RENAMED, with the surfaces renamed (DONE) and already labelled for it (ADOPTED)."""
    summary = f"Renamed {worktree.label} to {renamed.label}"
    if len(done) > 0:
        summary += ", with " + _joined(_surface_counts(done), "and")
    else:
        summary += "; no session or space was renamed"
    if len(adopted) > 0:
        verb = "belongs" if len(adopted) == 1 else "belong"
        summary += f"; {_joined(_surface_counts(adopted), 'and')} already named {renamed.label} now {verb} to it"
    return f"{summary}; its folder stays {display_path(worktree.path)}"


def _surface_counts(surfaces: Sequence[OpenSurface]) -> list[str]:
    """Count SURFACES per app, such as ``2 Rex sessions``."""
    return [
        _count(count, f"{driver.app_name} {driver.surface_noun}")
        for driver, count in _per_app(surfaces)
    ]


def remove_worktree(
    worktree: Worktree, drivers: Sequence[SurfaceDriver], *, cwd: Path, dry_run: bool
) -> None:
    """Delete WORKTREE's checkout, refusing while it is open in any app's surface, programs run in it, or it has unsaved work.

    Unsaved work is as reset_worktree defines it; programs are those
    ``processes_working_in`` finds, which also catches apps with no driver.
    When the programs cannot be listed, nothing is deleted. Every reason to
    refuse is reported at once, each with the commands that clear it. The worktree's
    revisions stay in the repository; ignored files in its checkout, such as
    build output, are deleted with it. When CWD is inside the checkout, the
    caller is told to leave the deleted directory.
    """
    blockers: list[str] = []
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) > 0:
        places = " and ".join(
            _count(count, f"{driver.app_name} {driver.surface_noun}")
            for driver, count in _per_app(surfaces)
        )
        them = "it" if len(surfaces) == 1 else "them"
        blockers.append(
            f"it is open in {places}; close {them} with: worktrees close {worktree.label}"
        )
    processes = processes_working_in(worktree.path)
    if len(processes) > 0:
        blockers.append(_processes_blocker(processes))
    unsaved = read_status(worktree).unsaved
    if len(unsaved) > 0:
        blockers.append(_unsaved_work_blocker(worktree, unsaved))
    if len(blockers) > 0:
        raise _refusal("remove", worktree, blockers)

    plan = f"Remove {worktree.label}: delete its folder {worktree.path}; its revisions stay in the repository"
    if dry_run:
        delete_checkout(worktree, dry_run=True)
        print(plan)
        print("Dry run; nothing changed.")
        return

    print(plan)
    _ = sys.stdout.flush()
    checkout = worktree.path.resolve()
    delete_checkout(worktree, dry_run=False)
    if cwd == checkout or checkout in cwd.parents:
        print(
            f"This shell's directory was inside {worktree.path}, which is gone; cd elsewhere",
            file=sys.stderr,
        )


def _per_app(surfaces: Sequence[OpenSurface]) -> list[tuple[SurfaceDriver, int]]:
    """Count SURFACES per app, in the order the apps first appear."""
    counts: dict[str, tuple[SurfaceDriver, int]] = {}
    for entry in surfaces:
        driver, count = counts.get(entry.driver.app_id, (entry.driver, 0))
        counts[entry.driver.app_id] = (driver, count + 1)
    return list(counts.values())


def _count(number: int, noun: str) -> str:
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"


def _refusal(
    command: str, worktree: Worktree, blockers: Sequence[str]
) -> WorktreeError:
    """The error for COMMAND refusing WORKTREE for BLOCKERS, each a reason with how to clear it."""
    reasons = "\n".join(f"- {blocker}" for blocker in blockers)
    return WorktreeError(
        f"refusing to {command} {worktree.label}:\n{reasons}\nthen run again: worktrees {command} {worktree.label}"
    )


def _processes_blocker(processes: Sequence[Process]) -> str:
    """Describe the PROCESSES running in a worktree's folder, with how to end them."""
    listing = "\n".join(
        f"    {process.pid}  {process.command}  {process.cwd}" for process in processes
    )
    pids = " ".join(str(process.pid) for process in processes)
    verb, them = ("is", "it") if len(processes) == 1 else ("are", "them")
    return (
        f"{_count(len(processes), 'program')} {verb} running in its folder:\n{listing}\n"
        + f"  exit {them} or cd out of the folder; stop any left with: kill {pids}"
    )


def _unsaved_work_blocker(worktree: Worktree, unsaved: Sequence[Revision]) -> str:
    """Describe WORKTREE's UNSAVED revisions, newest first, with the jj commands that keep or drop them.

    A bookmark on the newest revision keeps every unsaved revision, since
    each one beneath it is then under a bookmark too. The commands run jj in
    WORKTREE's own workspace, so they work from any directory, and so a jj
    configuration that makes other workspaces' working copies immutable does
    not refuse abandoning the worktree's.
    """
    revisions = "\n".join(f"    {_describe_revision(revision)}" for revision in unsaved)
    jj = f"jj -R {shlex.quote(str(worktree.path))}"
    change_ids = " ".join(revision.change_id for revision in unsaved)
    return (
        f"it has work that is not in {TRUNK} and not under a bookmark:\n{revisions}\n"
        + f"  keep it:  {jj} bookmark create NAME -r {unsaved[0].change_id}\n"
        + f"  drop it:  {jj} abandon {change_ids}"
    )


def _describe_revision(revision: Revision) -> str:
    summary = revision.summary if revision.summary != "" else "(no description)"
    return f"{revision.change_id} {summary}{' (empty)' if revision.is_empty else ''}"


def add_repository(
    path: str | None, name: str | None, cwd: Path, drivers: Sequence[SurfaceDriver]
) -> None:
    """Register the repository PATH is in, or CWD is in without PATH, under NAME, by register_repository's rules.

    PATH may be the main checkout, one of its worktrees, or a folder inside
    either, relative to CWD or starting with ``~``. NAME defaults to the main
    checkout's folder name. What happened is printed: registering a
    repository already registered under NAME, or without NAME, says so and
    succeeds. Raises WorktreeError when the folder is missing or outside a jj
    repository, and when register_repository refuses.
    """
    folder = cwd if path is None else cwd / Path(path).expanduser()
    if not folder.is_dir():
        raise WorktreeError(
            f"no folder {path}; give a folder in the repository to register"
        )
    try:
        checkout = main_checkout(folder)
    except RepositoryNotFoundError:
        raise WorktreeError(
            f"{display_path(folder)} is not in a jj repository; run worktrees repo add inside the repository, or give its path"
        ) from None

    def suggested_add(repository_name: str) -> str:
        command = f"worktrees repo add --name {repository_name}"
        return command if path is None else f"{command} {shlex.quote(str(checkout))}"

    _, report = register_repository(
        checkout, name, drivers, suggested_add=suggested_add
    )
    print(report)


def register_repository(
    checkout: Path,
    requested_name: str | None,
    drivers: Sequence[SurfaceDriver],
    *,
    suggested_add: Callable[[str], str],
    new_worktree_name: str | None = None,
) -> tuple[Repository, str]:
    """Register the main checkout CHECKOUT under REQUESTED_NAME, or its folder name without one.

    Returns the registered repository and a line saying what happened. Under
    the registry's lock, NEW_WORKTREE_NAME, the name of a worktree new is
    about to create, is checked first when given: a label
    ``<name>/NEW_WORKTREE_NAME`` longer than one of DRIVERS' apps accepts is
    refused with check_label_fits's message, measured with the name CHECKOUT
    is, or is to be, registered under. Then these rules apply in order:

    1. A CHECKOUT already registered is returned as it is when
       REQUESTED_NAME is None or its name; another REQUESTED_NAME is refused.
    2. A name breaking the NAME rule is refused.
    3. A name registered for a folder that no longer exists is pointed at
       CHECKOUT, keeping its position and other fields, so its labels stay.
    4. A name registered for another repository is refused.
    5. A name that would make the label of one of CHECKOUT's existing
       worktrees longer than one of DRIVERS' apps accepts is refused, before
       rule 3's move as before a new entry.

    Each refusal raises WorktreeError and registers nothing. Those of rules 4
    and 5, and of rule 2 for the folder name, suggest the command
    SUGGESTED_ADD returns for a given repository name.
    """
    with editing_registry() as registry:
        registered = registry.repositories
        existing = registered_repository_at(checkout, registered)
        if existing is not None:
            if new_worktree_name is not None:
                check_label_fits(existing.name, new_worktree_name, drivers)
            if requested_name is None or requested_name == existing.name:
                return (
                    existing,
                    f"{display_path(checkout)} is already registered as {existing.name}",
                )
            raise WorktreeError(
                f"{display_path(checkout)} is already registered as {existing.name}; "
                + f"rename it with: worktrees repo rename {existing.name} {shlex.quote(requested_name)}"
            )

        name = checkout.name if requested_name is None else requested_name
        if new_worktree_name is not None:
            check_label_fits(name, new_worktree_name, drivers)
        if not follows_name_rule(name):
            message = f"repository name {name!r} must be one path component that does not start with -"
            if requested_name is None:
                message += (
                    f"; register it under another name with: {suggested_add('NAME')}"
                )
            raise WorktreeError(message)

        taken = next(
            (repository for repository in registered if repository.name == name), None
        )
        if taken is not None and taken.checkout.is_dir():
            raise WorktreeError(
                f"{name} already names the repository {display_path(taken.checkout)}; register this one under "
                + f"another name with: {suggested_add(f'{checkout.parent.name}-{checkout.name}')}"
            )
        for worktree in repository_worktrees(Repository(name=name, checkout=checkout)):
            breach = label_limit_breach(worktree.label, drivers)
            if breach is not None:
                raise WorktreeError(
                    f"{breach}; register the repository under a shorter name with: {suggested_add('NAME')}"
                )

        if taken is not None:
            moved = registry.move(name, checkout)
            return (
                moved,
                f"Moved {name} from {display_path(taken.checkout)} to {display_path(checkout)}",
            )
        added = registry.add(name, checkout)
        return (
            added,
            f"Registered {display_path(checkout)} as {name}, so its worktrees are managed",
        )


def rename_repository(
    old: str,
    new: str,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> None:
    """Rename REGISTERED repository OLD to NEW, then relabel every surface of its worktrees, in every app in DRIVERS.

    The registry entry keeps its position, path, and other fields; no folder
    moves. A surface labelled ``OLD/<worktree name>`` is relabelled
    ``NEW/<worktree name>`` in place, and one already labelled so is left as
    it is and counted with them. NEW equal to OLD changes nothing.

    Raises WorktreeError, changing nothing, when OLD is not registered, NEW
    breaks the NAME rule or names another repository, a worktree's new label
    is longer than one app in DRIVERS accepts, or the worktrees of OLD's
    existing folder cannot be listed; and SurfaceError, changing nothing,
    when an app cannot be listed or lists a surface without an ID. Herdr
    with no window open has no spaces. A repository whose folder is gone has
    no worktrees, so no app is asked.

    A surface that fails to relabel after the registry changed does not stop
    the others; the summary is printed, and the WorktreeError raised gives
    each such surface's command to relabel it by hand. The registry rename
    stands.
    """
    repository = next(
        (repository for repository in registered if repository.name == old), None
    )
    if repository is None:
        raise WorktreeError(
            f"no repository is registered as {old}; see the registered repositories with: worktrees repo list"
        )
    if not follows_name_rule(new):
        raise WorktreeError(
            f"repository name {new!r} must be one path component that does not start with -"
        )
    if new == old:
        print(f"Repository {old} already has that name; nothing to rename")
        return
    taken = next(
        (repository for repository in registered if repository.name == new), None
    )
    if taken is not None:
        raise WorktreeError(
            f"{new} already names the repository {display_path(taken.checkout)}; choose another name"
        )

    worktrees = _repository_worktrees_to_relabel(repository)
    if len(worktrees) > 0:
        # A label grows with its worktree's name, so the longest name breaks a limit whenever any does.
        longest = max(worktrees, key=lambda worktree: len(worktree.name.encode()))
        breach = label_limit_breach(f"{new}/{longest.name}", drivers)
        if breach is not None:
            raise WorktreeError(_repository_name_limit_message(breach, longest))

    # Every app is listed, and its surfaces checked for IDs, before the registry changes, so a refusal changes nothing.
    relabels, kept = _surfaces_to_relabel(drivers, worktrees, new)

    with editing_registry() as registry:
        _ = registry.rename(old, new)
    done, failures = relabel_surfaces(relabels)

    # Listed app by app, so the summary names the apps in DRIVERS order.
    counted = sorted(
        [*(relabel.entry for relabel in done), *kept],
        key=lambda entry: list(drivers).index(entry.driver),
    )
    summary = f"Renamed repository {old} to {new}"
    if len(counted) > 0:
        summary += ", with " + _joined(_surface_counts(counted), "and")
    else:
        summary += "; no session or space was renamed"
    print(summary)
    if len(failures) > 0:
        _ = sys.stdout.flush()
        them = "it" if len(failures) == 1 else "them"
        unrenamed = _joined(
            _surface_counts([relabel.entry for relabel, _ in failures]), "and"
        )
        raise WorktreeError(
            f"{unrenamed} kept a label under {old}/, which no worktree has now; rename {them} by hand:\n"
            + _hand_relabel_lines(failures)
        )


def _repository_worktrees_to_relabel(repository: Repository) -> list[Worktree]:
    """Return REPOSITORY's worktrees, none when its folder is gone; raise WorktreeError when its existing folder's cannot be listed."""
    try:
        return repository_worktrees(repository)
    except WorktreeError as error:
        if not repository.checkout.is_dir():
            return []
        raise WorktreeError(
            f"could not list the worktrees of {repository.name} at {display_path(repository.checkout)}: {error}; nothing changed"
        ) from None


def _surfaces_to_relabel(
    drivers: Sequence[SurfaceDriver], worktrees: Sequence[Worktree], new: str
) -> tuple[list[Relabel], list[OpenSurface]]:
    """List each of WORKTREES' surfaces to relabel for repository name NEW, and those already labelled for it, app by app in DRIVERS order.

    Raises SurfaceError when an app cannot be listed or lists a surface
    without an ID. With no worktrees, no app is asked.
    """
    relabels: list[Relabel] = []
    kept: list[OpenSurface] = []
    if len(worktrees) == 0:
        return relabels, kept
    renamed = {
        worktree.label: Worktree(label=f"{new}/{worktree.name}", path=worktree.path)
        for worktree in worktrees
    }
    for driver in drivers:
        found = driver.surfaces_of([*worktrees, *renamed.values()])
        _check_surface_ids(
            driver, [surface for surfaces in found.values() for surface in surfaces]
        )
        for label, worktree in renamed.items():
            relabels.extend(
                Relabel(
                    entry=OpenSurface(driver=driver, surface=surface),
                    label=worktree.label,
                )
                for surface in found.get(label, [])
            )
            kept.extend(
                OpenSurface(driver=driver, surface=surface)
                for surface in found.get(worktree.label, [])
            )
    return relabels, kept


def _repository_name_limit_message(breach: LabelLimitBreach, worktree: Worktree) -> str:
    """Say that BREACH's label, WORKTREE's under a new repository name, is too long, and how many UTF-8 bytes the name may have.

    When WORKTREE's own name fills the limit, no repository name fits, and
    the message says to rename the worktree first instead.
    """
    room = breach.max_label_bytes - len(f"/{worktree.name}".encode())
    if room < 1:
        return (
            f"{breach}, and /{worktree.name} alone leaves no room for a repository name; "
            + f"rename the worktree first with: worktrees rename {worktree.label} NEW"
        )
    return f"{breach}, so give the repository a name of at most {room} bytes"


def remove_repository(
    reference: str | None,
    cwd: Path,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> None:
    """Unregister the REGISTERED repository REFERENCE names, or CWD is in without it, leaving its worktrees and their surfaces as they are.

    REFERENCE is a registered name, tried first, or a registered main
    checkout as ``repo list`` prints it, which need not exist any more, or a
    folder in a registered repository. The worktrees the repository still
    has are listed, with the surfaces each is open in, since they then
    disappear from every other command, followed by the command that manages
    them again under the same labels. Raises WorktreeError when the
    repository is not registered.
    """
    repository = _registered_repository(reference, cwd, registered)
    try:
        worktrees = repository_worktrees(repository)
    except WorktreeError:
        # A checkout that is gone, or no longer a repository, has no worktrees to list.
        worktrees: list[Worktree] = []
    surfaces = surfaces_by_label(drivers, worktrees)

    with editing_registry() as registry:
        if any(entry.name == repository.name for entry in registry.repositories):
            registry.remove(repository.name)
    print(f"Unregistered {display_path(repository.checkout)}")
    if len(worktrees) == 0:
        return

    if len(worktrees) == 1:
        print("Its worktree is no longer managed; it stays on disk with its work:")
    else:
        print(
            f"Its {len(worktrees)} worktrees are no longer managed; they stay on disk with their work:"
        )
    for worktree in worktrees:
        open_in = surfaces.get(worktree.label, [])
        line = f"  {worktree.label}  {worktree.path}"
        if len(open_in) > 0:
            places = " and ".join(
                _count(count, f"{driver.app_name} {driver.surface_noun}")
                for driver, count in _per_app(open_in)
            )
            line += f"  (open in {places}, which {'stays' if len(open_in) == 1 else 'stay'} open)"
        print(line)
    them = "it" if len(worktrees) == 1 else "them"
    print(
        f"To manage {them} again, run: worktrees repo add --name {shlex.quote(repository.name)} "
        + shlex.quote(str(repository.checkout))
    )


def _registered_repository(
    reference: str | None, cwd: Path, registered: Sequence[Repository]
) -> Repository:
    """Return the repository in REGISTERED that REFERENCE names, or that CWD is in without REFERENCE.

    A registered name is tried first; otherwise REFERENCE is a path, relative
    to CWD or starting with ``~``. Raises WorktreeError when it names no
    registered repository.
    """
    if reference is not None:
        named = next(
            (repository for repository in registered if repository.name == reference),
            None,
        )
        if named is not None:
            return named

    if reference is None:
        try:
            target = main_checkout(cwd)
        except RepositoryNotFoundError:
            raise WorktreeError(
                "not in a jj repository; give the name of a registered repository, as worktrees repo list prints it"
            ) from None
    else:
        target = cwd / Path(reference).expanduser()

    candidates = [target]
    if reference is not None and target.is_dir():
        # A folder inside the repository, such as one of its worktrees, names its main checkout.
        try:
            candidates.append(main_checkout(target))
        except RepositoryNotFoundError:
            pass
    for candidate in candidates:
        repository = registered_repository_at(candidate, registered)
        if repository is not None:
            return repository
    if reference is not None and "/" not in reference and not target.exists():
        raise WorktreeError(
            f"no repository is registered as {reference}; see the registered repositories with: worktrees repo list"
        )
    raise WorktreeError(
        f"{display_path(target)} is not registered; see the registered repositories with: worktrees repo list"
    )


def list_repositories(registered: Sequence[Repository], *, names_only: bool) -> None:
    """Print each REGISTERED repository's name and main checkout, with ``~`` expanded, in aligned columns.

    With NAMES_ONLY, only the names are printed, one per line, for scripts.
    stderr says when there are none.
    """
    if len(registered) == 0:
        print(
            "No repositories registered; register one with: worktrees repo add",
            file=sys.stderr,
        )
        return
    width = max(len(repository.name) for repository in registered)
    for repository in registered:
        print(
            repository.name
            if names_only
            else f"{repository.name.ljust(width)}  {repository.checkout}"
        )


def migrate_registry(drivers: Sequence[SurfaceDriver], *, dry_run: bool) -> None:
    """Convert the old plain registry to repositories.json, then relabel surfaces from path-based labels to registry names.

    Conversion runs while repositories.json does not exist and the old
    registry does, and needs no app: it registers the old registry's
    repositories as _converted_repositories names them, and refuses, writing
    nothing, when one cannot be named.

    Relabelling then gives every surface in DRIVERS' apps carrying a
    registered worktree's path-based label (REPO as
    path_based_repository_label reports it) that differs from its current
    label the current label, in place. On a run that does not convert, a
    path-based label that is another registered worktree's current label is
    left to that worktree and reported with the commands that relabel it by
    hand. A worktree's surfaces are not relabelled in an app whose label
    limit its current label breaks; that, like every conversion's worktree
    breaking a limit, is warned about. Every app is listed before anything
    is relabelled; an app that cannot be listed, Herdr with no window open
    included, is reported as not checked and the rest go on.

    stdout gets one line per change, or ``Nothing to migrate``; stderr then
    gets the warnings, the labels left alone, and the apps not checked. With
    DRY_RUN, the same is printed and nothing changes. Raises WorktreeError
    when conversion refuses or a relabel fails, giving each failure's hand
    command, and SurfaceError, relabelling nothing, when an app lists a
    surface without an ID.
    """
    is_converting = not registry_path().exists() and old_registry_path().exists()
    if is_converting:
        repositories = _converted_repositories(read_old_registry())
        for repository in repositories:
            print(f"Register {display_path(repository.checkout)} as {repository.name}")
        print(
            f"Stop reading {display_path(old_registry_path())}, which stays as it is and can be deleted"
        )
        if not dry_run:
            write_converted_registry(repositories)
    else:
        repositories = registered_repositories()

    inventory = discover_worktrees(repositories)
    warnings = [_unreadable_warning(unreadable) for unreadable in inventory.unreadable]
    path_based = _worktrees_by_path_based_label(
        repositories, inventory.worktrees, warnings
    )
    # Conversion warns about every worktree whose label breaks a limit; later runs only about those it then does not relabel.
    breaching: list[Worktree] = []
    if is_converting:
        breaching = [
            worktree
            for worktree in inventory.worktrees
            if label_limit_breach(worktree.label, drivers) is not None
        ]

    # Every app is listed before anything is relabelled, so a surface is relabelled by its ID even after another took its old label.
    listed, not_checked = _surfaces_by_path_based_label(drivers, path_based)
    current = {worktree.label: worktree for worktree in inventory.worktrees}
    relabels: list[Relabel] = []
    left: dict[str, list[OpenSurface]] = {}
    for driver, found in listed:
        _check_surface_ids(
            driver, [surface for surfaces in found.values() for surface in surfaces]
        )
        for path_label, surfaces in found.items():
            worktree = path_based[path_label]
            entries = [
                OpenSurface(driver=driver, surface=surface) for surface in surfaces
            ]
            if not is_converting and path_label in current:
                left.setdefault(path_label, []).extend(entries)
            elif label_limit_breach(worktree.label, [driver]) is not None:
                if worktree not in breaching:
                    breaching.append(worktree)
            else:
                relabels.extend(
                    Relabel(entry=entry, label=worktree.label) for entry in entries
                )

    for relabel in relabels:
        driver = relabel.entry.driver
        print(
            f"Rename {driver.app_name} {driver.surface_noun} {relabel.entry.surface.label} to {relabel.label}"
        )
    if not is_converting and len(relabels) == 0:
        print("Nothing to migrate")
    _ = sys.stdout.flush()
    for worktree in breaching:
        breach = label_limit_breach(worktree.label, drivers)
        if breach is not None:
            limit_message = _label_limit_message(
                breach, worktree.repository_name, renaming=worktree.label
            )
            warnings.append(f"{PROGRAM}: warning: {limit_message}")
    reports = [
        _left_label_report(label, entries, current[label], path_based[label])
        for label, entries in left.items()
    ]
    for line in [*warnings, *reports, *not_checked]:
        print(line, file=sys.stderr)
    if dry_run:
        print("Dry run; nothing changed.")
        return

    _, failures = relabel_surfaces(relabels)
    if len(failures) > 0:
        them = "it" if len(failures) == 1 else "them"
        kept = _joined(
            _surface_counts([relabel.entry for relabel, _ in failures]), "and"
        )
        raise WorktreeError(
            f"{kept} kept a path-based label; rename {them} by hand:\n"
            + _hand_relabel_lines(failures)
        )


def _surfaces_by_path_based_label(
    drivers: Sequence[SurfaceDriver], path_based: dict[str, Worktree]
) -> tuple[list[tuple[SurfaceDriver, dict[str, list[Surface]]]], list[str]]:
    """List the surfaces carrying each label in PATH_BASED, app by app in DRIVERS order.

    Returns each app listed with its surfaces by label, and a report line for
    each app that could not be listed, Herdr with no window open included.
    With no labels to look for, no app is asked.
    """
    if len(path_based) == 0:
        return [], []
    stand_ins = [
        Worktree(label=label, path=worktree.path)
        for label, worktree in path_based.items()
    ]
    listed: list[tuple[SurfaceDriver, dict[str, list[Surface]]]] = []
    not_checked: list[str] = []
    for driver in drivers:
        try:
            listed.append((driver, driver.strict_surfaces_of(stand_ins)))
        except SurfaceError as error:
            # A missing window's own message ends by saying to run again, which this line says already.
            reason = (
                "no window is open" if isinstance(error, NoWindowError) else str(error)
            )
            not_checked.append(
                f"{PROGRAM}: {driver.app_name} not checked: {reason}; "
                + f"run worktrees repo migrate again to relabel its {driver.surface_noun}s"
            )
    return listed, not_checked


def _converted_repositories(checkouts: Sequence[Path]) -> list[Repository]:
    """Name each of CHECKOUTS, the old registry's main checkouts in order, as conversion registers them.

    Each is named after its folder, or ``<parent folder>-<folder>`` when an
    earlier one took that name. Raises WorktreeError, naming every checkout
    that cannot be named so, when a name breaks the NAME rule or is still
    taken.
    """
    repositories: list[Repository] = []
    problems: list[str] = []
    for checkout in checkouts:
        name = checkout.name
        if any(repository.name == name for repository in repositories):
            name = f"{checkout.parent.name}-{checkout.name}"
        taken = next(
            (repository for repository in repositories if repository.name == name), None
        )
        if not follows_name_rule(name):
            problems.append(
                f"- {display_path(checkout)}: {name!r} is not one path component that does not start with -"
            )
        elif taken is not None:
            problems.append(
                f"- {display_path(checkout)}: {name} already names {display_path(taken.checkout)}"
            )
        else:
            repositories.append(Repository(name=name, checkout=checkout))
    if len(problems) > 0:
        raise WorktreeError(
            f"cannot name every repository in {old_registry_path()}:\n"
            + "\n".join(problems)
            + f"\nwrite {registry_path()} by hand instead, in the shape worktrees --help shows; nothing changed"
        )
    return repositories


def _worktrees_by_path_based_label(
    repositories: Sequence[Repository],
    worktrees: Sequence[Worktree],
    warnings: list[str],
) -> dict[str, Worktree]:
    """Return each of WORKTREES, of REPOSITORIES, whose path-based label differs from its label, by that path-based label.

    A repository whose path-based REPO jjx cannot report is skipped, with a
    warning appended to WARNINGS.
    """
    by_name = {repository.name: repository for repository in repositories}
    prefixes: dict[str, str | None] = {}
    found: dict[str, Worktree] = {}
    for worktree in worktrees:
        repository = by_name[worktree.repository_name]
        if repository.name not in prefixes:
            try:
                prefixes[repository.name] = path_based_repository_label(
                    repository.checkout
                )
            except WorktreeError as error:
                prefixes[repository.name] = None
                warnings.append(
                    _unreadable_warning(
                        UnreadableRepository(repository=repository, reason=str(error))
                    )
                )
        prefix = prefixes[repository.name]
        if prefix is not None and f"{prefix}/{worktree.name}" != worktree.label:
            found[f"{prefix}/{worktree.name}"] = worktree
    return found


def _left_label_report(
    label: str, entries: Sequence[OpenSurface], owner: Worktree, other: Worktree
) -> str:
    """Say that ENTRIES, carrying LABEL, are left to OWNER, whose label it is, though it is OTHER's path-based label.

    The report gives the commands that relabel them for OTHER, in case they were meant for it.
    """
    counts = _joined(_surface_counts(entries), "and")
    commands = "\n".join(
        f"  {entry.driver.rename_command(entry.surface, other.label)}"
        for entry in entries
    )
    return (
        f"{PROGRAM}: left {counts} labelled {label} to worktree {owner.label} at {display_path(owner.path)}, "
        + f"whose label it is; if meant for worktree {other.label} at {display_path(other.path)}, "
        + f"whose old path-based label it was, relabel by hand:\n{commands}"
    )
