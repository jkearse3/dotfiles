"""worktrees: reusable jj worktrees, each opened in terminal app sessions.

A worktree is a jj workspace of a registered repository, labelled
``REPO/NAME`` with REPO the name its repository is registered under and NAME
the jj workspace name (see ``worktrees.worktree``), kept and reused across
tasks or removed when done, and open in any number of terminal app surfaces.
Its folder keeps jjx's path-based layout under ``~/.worktrees``, is named
once, at creation, and keeps that name after a rename. Only repositories in
the registry, ``repositories.json`` (see ``worktrees.registry``), are
managed: ``new`` registers its repository under its folder name, ``repo add``
registers one under any name, ``repo rename`` renames one and relabels its
worktrees' sessions, ``repo remove`` unregisters one, and ``repo
list`` lists them. While only the old plain registry exists, every command
but ``repo migrate`` refuses; ``repo migrate`` converts it and relabels the
sessions still under path-based labels. ``new`` creates a
worktree under ``~/.worktrees`` and opens it with --open; ``open`` shows it
in the app it runs in, or the apps ``--app`` names, creating a surface where
it has none; and ``list`` lists every worktree with its state and where it is
open. ``rename`` renames a worktree's jj workspace and every surface it is
open in; the folder stays where it is. ``reset`` moves a worktree whose work
is safe onto a new change on trunk() and ``close`` closes every surface it is
open in; each leaves the other alone. ``remove`` deletes a worktree's folder
once it is open nowhere, no program runs in it, and its work is safe.
Refusals name the commands that clear them. With --close, remove confirms
and closes sessions first.
Interactive rename, reset, close and remove default to the current managed
workspace, falling back to the picker. Interactive open picks when given no
name. JSON calls require names and open defaults to the sole supported app.
Confirm JSON close, reset and remove with a token from --dry-run --json.
Surfaces, such as Rex sessions, are reached through ``worktrees.surfaces``.
"""

from __future__ import annotations

import argparse
import json
import shlex
import sys
from collections.abc import Callable, Sequence
from contextlib import redirect_stdout
from pathlib import Path

from worktrees.commands.close import close_worktree
from worktrees.commands.list import (
    current_repository,
    list_worktree_references,
    list_worktrees,
)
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
from worktrees.listing import registered_inventory
from worktrees.messages import PROGRAM, joined
from worktrees.operation import Operation, RequestError
from worktrees.picker import PickerUnavailableError, pick_worktree
from worktrees.registry import registered_repositories
from worktrees.surfaces import SurfaceDriver, SurfaceError, all_drivers
from worktrees.worktree import (
    TRUNK,
    Repository,
    Worktree,
    WorktreeError,
    WorktreeNotFoundError,
    check_worktree_name,
    resolve_worktree,
)


def main(argv: Sequence[str] | None = None) -> int:
    """Run the worktrees command line; return its exit status."""
    parser, command_parsers = _parser()
    arguments = parser.parse_args(argv)
    operation = Operation(
        command=arguments.command,
        as_json=arguments.command != "list" and getattr(arguments, "json", False),
        dry_run=getattr(arguments, "dry_run", False),
        confirm=getattr(arguments, "confirm", None),
    )
    try:
        # Keep progress and diagnostics off the result stream.
        if operation.as_json:
            with redirect_stdout(sys.stderr):
                _dispatch(arguments, operation)
            print(json.dumps(operation.result()))
        else:
            _dispatch(arguments, operation)
    except PickerUnavailableError as error:
        # Without fzf the command still works given a WORKTREE, so show how.
        print(f"{PROGRAM}: {error}; give a WORKTREE instead\n", file=sys.stderr)
        print(command_parsers[arguments.command].format_help(), end="", file=sys.stderr)
        return USAGE_ERROR
    except (WorktreeError, SurfaceError, OSError) as error:
        if operation.as_json:
            print(json.dumps(operation.result(error)))
        elif arguments.command == "list" and arguments.json and arguments.current:
            print(json.dumps({"error": "inventory_failed", "message": str(error)}))
        print(f"{PROGRAM}: {error}", file=sys.stderr)
        return 1
    return 0


def _dispatch(arguments: argparse.Namespace, operation: Operation) -> None:
    drivers = all_drivers()
    cwd = Path.cwd()
    is_migrate: bool = (
        arguments.command == "repo" and arguments.repo_command == "migrate"
    )
    registered = [] if is_migrate else registered_repositories()
    if arguments.command == "list" and arguments.current:
        registered = [current_repository(cwd, registered)]
    match arguments.command:
        case "new":
            worktree = new_worktree(
                arguments.name, arguments.base, cwd, drivers, registered, operation
            )
            operation.target(worktree)
            operation.effects["created"] = True
            print(worktree.path)
            if arguments.open:
                try:
                    open_in_apps(worktree, drivers, operation)
                except (SurfaceError, WorktreeError) as error:
                    if operation.as_json:
                        raise
                    command = [PROGRAM, "open", worktree.label]
                    for driver in drivers:
                        command.extend(["--app", driver.app_id])
                    retry = shlex.join(command)
                    raise WorktreeError(
                        f"{error}; created {worktree.label}, retry with: {retry}"
                    ) from error
        case "open" | "rename" | "reset" | "close" | "remove":
            if operation.noninteractive and arguments.worktree is None:
                raise RequestError("target_required", "give an explicit worktree name")
            if operation.dry_run and operation.confirm is not None:
                raise RequestError("invalid_request", "choose --dry-run or --confirm")
            if arguments.command == "rename":
                check_worktree_name(arguments.new_name)
            try:
                worktree = _given_or_picked_worktree(
                    arguments, cwd, drivers, registered
                )
            except WorktreeNotFoundError as error:
                if operation.confirm is not None:
                    raise RequestError(
                        "stale_confirmation",
                        "confirmed worktree is no longer available",
                    ) from error
                raise
            if worktree is None:
                return
            operation.target(worktree)
            if (
                arguments.command in ("close", "reset", "remove")
                and operation.as_json
                and not operation.dry_run
                and operation.confirm is None
            ):
                raise RequestError(
                    "confirmation_required",
                    "preview with --dry-run --json first, then supply --confirm TOKEN",
                )
            match arguments.command:
                case "open":
                    apps = _chosen_apps(
                        arguments.apps,
                        drivers,
                        default=lambda: (
                            drivers
                            if operation.as_json and len(drivers) == 1
                            else [_caller_app(drivers)]
                        ),
                    )
                    open_in_apps(worktree, apps, operation)
                    print(worktree.path)
                case "rename":
                    rename_worktree(worktree, arguments.new_name, drivers, operation)
                case "reset":
                    reset_worktree(worktree, operation)
                case "close":
                    apps = _chosen_apps(
                        arguments.apps, drivers, default=lambda: drivers
                    )
                    close_worktree(worktree, apps, operation)
                case "remove":
                    remove_worktree(
                        worktree,
                        drivers,
                        operation,
                        cwd=cwd,
                        close=arguments.close,
                        implicit=arguments.worktree is None,
                    )
        case "list" if arguments.names:
            list_worktree_references(cwd, registered)
        case "list":
            list_worktrees(
                drivers,
                cwd,
                registered,
                as_json=arguments.json,
                current=arguments.current,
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
                    remove_repository(arguments.repository, cwd, drivers, registered)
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


def _given_or_picked_worktree(
    arguments: argparse.Namespace,
    cwd: Path,
    drivers: Sequence[SurfaceDriver],
    registered: Sequence[Repository],
) -> Worktree | None:
    """Return the worktree the command's WORKTREE argument names, or the default target.

    WORKTREE names a worktree of a REGISTERED repository; without it, the
    current managed workspace is used except for open, otherwise fzf picks.
    None means the picker closed without a pick and the command does nothing.
    """
    inventory = registered_inventory(registered)
    if arguments.worktree is not None:
        return resolve_worktree(arguments.worktree, cwd, inventory, registered)
    if arguments.command != "open":
        # Stop at a nested checkout even if it isn't registered.
        for root in (cwd, *cwd.parents):
            if (root / ".jj").exists() or (root / ".git").exists():
                for worktree in inventory.worktrees:
                    if worktree.path.resolve() == root:
                        return worktree
                break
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
    reference = (
        "NAME in the current repository, or REPO/NAME as worktrees list shows it"
    )
    worktree_help = (
        f"{reference}; omit for the current worktree or pick with fzf outside one"
    )

    new = commands.add_parser(
        "new",
        help="create a worktree in the current repository, optionally open it with -o",
    )
    _ = new.add_argument(
        "name", metavar="NAME", help="the worktree's name, one path component"
    )
    _ = new.add_argument(
        "--base",
        default=TRUNK,
        metavar="REV",
        help=f"revision to start on (default: {TRUNK})",
    )

    _ = new.add_argument(
        "-o", "--open", action="store_true", help=f"open the new worktree in {apps}"
    )

    open_ = commands.add_parser(
        "open",
        help=f"show a worktree in {apps}, creating its {joined(app_surfaces, 'or')} there if needed",
    )
    _ = open_.add_argument(
        "worktree",
        nargs="?",
        metavar="WORKTREE",
        help=f"{reference}; omit to pick with fzf",
    )
    _ = open_.add_argument(
        "--app",
        action="append",
        dest="apps",
        choices=app_ids,
        metavar="APP",
        help=f"show it in APP; repeat for several (default: the calling app, or the sole app with --json; {app_choices})",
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
    _ = rename.add_argument("worktree", nargs="?", metavar="OLD", help=worktree_help)
    _ = rename.add_argument(
        "new_name",
        metavar="NEW",
        help="its new name, one path component that does not start with -; the repository stays the same",
    )

    list_ = commands.add_parser(
        "list",
        help="list every registered repository's worktrees with their state, where they are open, and their task",
    )
    _ = list_.add_argument(
        "--current",
        action="store_true",
        help="only the registered repository containing the current directory",
    )
    list_format = list_.add_mutually_exclusive_group()
    _ = list_format.add_argument(
        "--json",
        action="store_true",
        help='print a JSON array instead of a table; each worktree\'s "open" lists an {"app", "id"} object per '
        + f"{joined(app_surfaces, 'or')} it is open in. Check open_errors and process_error before inferring inactivity",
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
    _ = reset.add_argument(
        "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
    )
    _ = reset.add_argument(
        "--dry-run", action="store_true", help="say what reset would do, and do nothing"
    )

    close = commands.add_parser(
        "close",
        help=f"close every {joined(app_surfaces, 'and')} a worktree is open in; its work stays",
    )
    _ = close.add_argument(
        "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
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
        description="Delete the checkout, including ignored files. Revisions stay in the repository. "
        "Removing the current worktree by default or using --close asks for confirmation.",
        help=f"delete a worktree's folder (use -c to close sessions first); refuses while it is open in {apps}, programs run in it, or it has unsaved work",
    )
    _ = remove.add_argument(
        "worktree", nargs="?", metavar="WORKTREE", help=worktree_help
    )
    _ = remove.add_argument(
        "-c",
        "--close",
        action="store_true",
        help=f"confirm and close all its {plural_app_surfaces} before removal; remaining programs or unsaved work still block deletion",
    )
    _ = remove.add_argument(
        "--dry-run",
        action="store_true",
        help="show the plan and check for blockers without closing or deleting anything",
    )

    for lifecycle in (new, open_, rename, reset, close, remove):
        _ = lifecycle.add_argument(
            "--json",
            action="store_true",
            help="require explicit names and print one JSON result without prompting",
        )
    for disruptive in (reset, close, remove):
        _ = disruptive.add_argument(
            "--confirm",
            metavar="TOKEN",
            help="apply a named --dry-run --json preview if its targets still match (required to execute with --json)",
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
    _ = repo_add.add_argument(
        "path",
        nargs="?",
        metavar="PATH",
        help="its main checkout, one of its worktrees, or a folder inside either (default: the current directory)",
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
    _ = repo_rename.add_argument(
        "repository",
        metavar="OLD",
        help="the repository's registered name, as worktrees repo list --names prints it",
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
    _ = repo_remove.add_argument(
        "repository",
        nargs="?",
        metavar="REPOSITORY",
        help="its name, its main checkout as repo list prints it, or a folder in the repository (default: the current directory)",
    )
    repo_list = repo_commands.add_parser(
        "list", help="print each registered repository's name and main checkout"
    )
    _ = repo_list.add_argument(
        "--names", action="store_true", help="print only the names, one per line"
    )
    migrate_help = (
        f"convert the old registry to repositories.json, and relabel {plural_app_surfaces} from path-based labels "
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


def completion_parser() -> argparse.ArgumentParser:
    """Return the parser main uses, with each argument's completion sources.

    argparse-completions calls this at build time to write the fish and zsh
    scripts; worktrees never imports argparse_completions when it runs.
    Worktree and repository names come from worktrees itself, so they match
    what its commands accept.
    """
    from argparse_completions import (
        Directories,
        Lines,
        Values,
        argument,
        complete_with,
    )

    parser, _ = _parser()
    worktrees = Lines((PROGRAM, "list", "--names"))
    for command in ("open", "rename", "reset", "close", "remove"):
        complete_with(argument(parser, command, "worktree"), worktrees)
    repositories = Lines((PROGRAM, "repo", "list", "--names"))
    for command in ("repo rename", "repo remove"):
        complete_with(argument(parser, command, "repository"), repositories)
    complete_with(
        argument(parser, "new", "--base"),
        Values({TRUNK: "Trunk", "@": "Current revision", "@-": "Parent revision"}),
        Lines(
            (
                "jj",
                "bookmark",
                "list",
                "--ignore-working-copy",
                "-T",
                'if(!remote && present, name ++ "\\n")',
            )
        ),
    )
    complete_with(argument(parser, "repo add", "path"), Directories())
    return parser
