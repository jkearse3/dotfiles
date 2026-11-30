"""worktrees: reusable jj worktrees, each opened in terminal app sessions and spaces.

A worktree is a jj workspace of a registered repository, labelled
``REPO/NAME`` with NAME the jj workspace name (see ``worktrees.worktree``),
kept and reused across tasks or removed when done, and open in any number of
terminal app surfaces. Its folder is named once, at creation, and keeps that
name after a rename. Only repositories in the registry (see
``worktrees.registry``) are managed: ``new`` registers its repository, and
``repo add`` and ``repo remove`` edit the registry. ``new`` creates a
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
from collections.abc import Callable, Sequence
from dataclasses import dataclass
from pathlib import Path

from worktrees.processes import Process, processes_working_in
from worktrees.registry import register, registered_repositories, unregister
from worktrees.surfaces import LabelLimitBreach, Surface, SurfaceDriver, SurfaceError, all_drivers, label_limit_breach
from worktrees.worktree import (
    TRUNK,
    Inventory,
    RepositoryNotFoundError,
    Revision,
    UnregisteredRepositoryError,
    Worktree,
    WorktreeError,
    check_name_unused,
    check_worktree_name,
    create_worktree,
    current_repository,
    delete_checkout,
    discover_worktrees,
    display_path,
    is_same_folder,
    main_checkout,
    read_status,
    rename_workspace,
    repository_worktrees,
    resolve_worktree,
    start_on_trunk,
)

PROGRAM = "worktrees"


def main(argv: Sequence[str] | None = None) -> int:
    """Run the worktrees command line; return its exit status."""
    parser, command_parsers = _parser()
    arguments = parser.parse_args(argv)
    drivers = all_drivers()
    cwd = Path.cwd()
    try:
        match arguments.command:
            case "new":
                print(new_worktree(arguments.name, arguments.base, cwd, drivers).path)
            case "open":
                if (worktree := _given_or_picked_worktree(arguments, cwd, drivers)) is not None:
                    apps = _chosen_apps(arguments.apps, drivers, default=lambda: [_caller_app(drivers)])
                    open_in_apps(worktree, apps)
                    print(worktree.path)
            case "rename":
                # NEW is checked before the picker opens, so a bad NEW never asks for a worktree.
                check_worktree_name(arguments.new_name)
                if (worktree := _given_or_picked_worktree(arguments, cwd, drivers)) is not None:
                    rename_worktree(worktree, arguments.new_name, drivers)
            case "list" if arguments.names:
                list_worktree_references(cwd)
            case "list":
                list_worktrees(drivers, cwd, as_json=arguments.json)
            case "reset":
                if (worktree := _given_or_picked_worktree(arguments, cwd, drivers)) is not None:
                    reset_worktree(worktree, dry_run=arguments.dry_run)
            case "close":
                if (worktree := _given_or_picked_worktree(arguments, cwd, drivers)) is not None:
                    apps = _chosen_apps(arguments.apps, drivers, default=lambda: drivers)
                    close_worktree(worktree, apps, dry_run=arguments.dry_run)
            case "remove":
                if (worktree := _given_or_picked_worktree(arguments, cwd, drivers)) is not None:
                    remove_worktree(worktree, drivers, cwd=cwd, dry_run=arguments.dry_run)
            case "repo":
                match arguments.repo_command:
                    case "add":
                        add_repository(arguments.path, cwd)
                    case "remove":
                        remove_repository(arguments.path, cwd, drivers)
                    case "list":
                        list_repositories()
                    case _:
                        raise AssertionError(f"unhandled repo command {arguments.repo_command}")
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
    arguments: argparse.Namespace, cwd: Path, drivers: Sequence[SurfaceDriver]
) -> Worktree | None:
    """Return the worktree the command's WORKTREE argument names, or, without one, the worktree picked in fzf.

    None means the picker closed without a pick, and the command does nothing.
    """
    registered = registered_repositories()
    inventory = _inventory(registered)
    if arguments.worktree is not None:
        return resolve_worktree(arguments.worktree, cwd, inventory, registered)
    return pick_worktree(drivers, cwd, inventory, registered, command=arguments.command)


def _inventory(registered: Sequence[Path]) -> Inventory:
    """Return the worktrees of the REGISTERED repositories, warning on stderr about each that cannot be read."""
    inventory = discover_worktrees(registered)
    for repository in inventory.unreadable:
        print(
            f"{PROGRAM}: warning: skipping registered repository {display_path(repository.checkout)}: "
            + f"{repository.reason}; unregister it with: worktrees repo remove {shlex.quote(str(repository.checkout))}",
            file=sys.stderr,
        )
    return inventory


def _note_if_unregistered(cwd: Path, registered: Sequence[Path]) -> None:
    """Say on stderr when CWD is in a repository that is not registered, whose worktrees are then missing from a listing."""
    try:
        checkout = main_checkout(cwd)
    except WorktreeError:
        return
    if not any(is_same_folder(checkout, path) for path in registered):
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
        raise WorktreeError(f"not running in {apps}; choose an app with --app ({choices})")
    names = " and ".join(driver.app_name for driver in hosts)
    raise WorktreeError(f"running in both {names}; choose one with --app ({choices})")


# The exit status argparse uses for a command line it cannot act on.
USAGE_ERROR = 2


def _parser() -> tuple[argparse.ArgumentParser, dict[str, argparse.ArgumentParser]]:
    """Return the command-line parser and each command's own parser, by command name."""
    drivers = all_drivers()
    # Help names the apps the commands look in, so it never claims an app they cannot see.
    apps = _joined([driver.app_name for driver in drivers], "or")
    app_surfaces = [f"{driver.app_name} {driver.surface_noun}" for driver in drivers]  # such as "Rex session"
    plural_app_surfaces = _joined([f"{app_surface}s" for app_surface in app_surfaces], "and")
    plural_surface_nouns = _joined([f"{driver.surface_noun}s" for driver in drivers], "or")  # such as "sessions"
    parser = argparse.ArgumentParser(
        prog=PROGRAM,
        description=(
            f"Reusable jj worktrees, opened in {plural_app_surfaces}. Only the worktrees of registered "
            + "repositories are managed, wherever their folders are: new registers its repository, and "
            + "repo add registers others. The registry is $XDG_CONFIG_HOME/worktrees/repositories "
            + "(~/.config when unset), one main checkout per line."
        ),
    )
    commands = parser.add_subparsers(dest="command", required=True)
    app_ids = [driver.app_id for driver in drivers]
    app_choices = ", ".join(app_ids)
    worktree_help = "NAME in the current repository, or REPO/NAME as worktrees list shows it; omit to pick with fzf"

    new = commands.add_parser(
        "new", help="create a worktree in the current repository, registering the repository if it is not"
    )
    _ = new.add_argument("name", metavar="NAME", help="the worktree's name, one path component")
    _ = new.add_argument("--base", default=TRUNK, metavar="REV", help=f"revision to start on (default: {TRUNK})")

    open_ = commands.add_parser(
        "open", help=f"show a worktree in {apps}, creating its {_joined(app_surfaces, 'or')} there if needed"
    )
    _ = open_.add_argument("worktree", nargs="?", metavar="WORKTREE", help=worktree_help)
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
    rename = commands.add_parser("rename", help=rename_help, description=f"{rename_help[0].upper()}{rename_help[1:]}.")
    _ = rename.add_argument("worktree", nargs="?", metavar="OLD", help=worktree_help)
    _ = rename.add_argument(
        "new_name",
        metavar="NEW",
        help="its new name, one path component that does not start with -; the repository stays the same",
    )

    list_ = commands.add_parser(
        "list", help="list every registered repository's worktrees with their state, where they are open, and their task"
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
        "reset", help=f"move a worktree without unsaved work onto a new change on trunk(); its {plural_app_surfaces} stay"
    )
    _ = reset.add_argument("worktree", nargs="?", metavar="WORKTREE", help=worktree_help)
    _ = reset.add_argument("--dry-run", action="store_true", help="say what reset would do, and do nothing")

    close = commands.add_parser(
        "close", help=f"close every {_joined(app_surfaces, 'and')} a worktree is open in; its work stays"
    )
    _ = close.add_argument("worktree", nargs="?", metavar="WORKTREE", help=worktree_help)
    _ = close.add_argument(
        "--app",
        action="append",
        dest="apps",
        choices=app_ids,
        metavar="APP",
        help=f"close only APP's {plural_surface_nouns}; repeat for several (default: every app; {app_choices})",
    )
    _ = close.add_argument("--dry-run", action="store_true", help="say what close would close, and do nothing")

    remove = commands.add_parser(
        "remove", help=f"delete a worktree's folder; refuses while it is open in {apps}, programs run in it, or it has unsaved work"
    )
    _ = remove.add_argument("worktree", nargs="?", metavar="WORKTREE", help=worktree_help)
    _ = remove.add_argument(
        "--dry-run", action="store_true", help="check that remove would succeed and say what it would delete"
    )

    repo = commands.add_parser("repo", help="register, unregister, or list the repositories whose worktrees are managed")
    repo_commands = repo.add_subparsers(dest="repo_command", required=True, metavar="COMMAND")
    repo_add = repo_commands.add_parser("add", help="register a repository, so its worktrees are managed")
    _ = repo_add.add_argument(
        "path",
        nargs="?",
        metavar="PATH",
        help="its main checkout, one of its worktrees, or a folder inside either (default: the current directory)",
    )
    repo_remove = repo_commands.add_parser(
        "remove",
        help=f"unregister a repository; its worktrees and their {plural_app_surfaces} stay, unmanaged",
    )
    _ = repo_remove.add_argument(
        "path",
        nargs="?",
        metavar="PATH",
        help="its main checkout as repo list prints it, or a folder in the repository (default: the current directory)",
    )
    _ = repo_commands.add_parser("list", help="print each registered repository's main checkout, one per line")
    return parser, dict(commands.choices)


def _joined(words: Sequence[str], conjunction: str) -> str:
    """Join WORDS as an English list ending in CONJUNCTION: ``A``, ``A or B``, ``A, B, or C``."""
    if len(words) <= 2:
        return f" {conjunction} ".join(words)
    return f"{', '.join(words[:-1])}, {conjunction} {words[-1]}"


def new_worktree(name: str, base: str, cwd: Path, drivers: Sequence[SurfaceDriver]) -> Worktree:
    """Create worktree NAME of the repository CWD is in, on BASE, as create_worktree does.

    A repository that is not registered is registered first, saying so on
    stderr, so the new worktree is managed. Raises WorktreeError, before
    registering or creating anything, when CWD is outside a jj repository or
    the worktree's label is longer than one of DRIVERS' apps accepts, and
    when create_worktree refuses.
    """
    check_worktree_name(name)
    try:
        repository = current_repository(cwd)
    except RepositoryNotFoundError as error:
        raise WorktreeError(f"{error}; run worktrees new inside the repository the worktree belongs to") from None
    check_label_fits(repository.label, name, drivers)

    if register(repository.checkout):
        print(f"Registered {display_path(repository.checkout)}, so its worktrees are managed", file=sys.stderr)
    return create_worktree(name, base, cwd, repository)


def check_label_fits(repository_label: str, name: str, drivers: Sequence[SurfaceDriver]) -> None:
    """Raise WorktreeError when label ``REPOSITORY_LABEL/NAME`` is longer than one of DRIVERS' apps accepts.

    The message says how many UTF-8 bytes NAME may have. new and rename run
    it before changing anything.
    """
    breach = label_limit_breach(f"{repository_label}/{name}", drivers)
    if breach is None:
        return
    raise WorktreeError(_label_limit_message(breach, repository_label, renaming=None))


def _label_limit_message(breach: LabelLimitBreach, repository_label: str, *, renaming: str | None) -> str:
    """Say that BREACH's label is too long, and how many UTF-8 bytes a worktree NAME of REPOSITORY_LABEL may have.

    RENAMING is the label of the existing worktree to suggest renaming, or
    None for a NAME not yet given to one. When REPOSITORY_LABEL alone fills
    the limit, no NAME fits, and the message says so instead.
    """
    room = breach.max_label_bytes - len(f"{repository_label}/".encode())
    if room < 1:
        return f"{breach}, and {repository_label}/ alone leaves no room for a name"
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
    listed = [(driver, driver.surfaces_of([worktree]).get(worktree.label, [])) for driver in apps]
    breach = label_limit_breach(worktree.label, [driver for driver, surfaces in listed if len(surfaces) == 0])
    if breach is not None:
        raise WorktreeError(_label_limit_message(breach, worktree.repository_label, renaming=worktree.label))

    for driver, surfaces in listed:
        if len(surfaces) > 0:
            surface = surfaces[0]
        else:
            surface = driver.create(worktree)
            print(f"Created {driver.app_name} {driver.surface_noun} {worktree.label}", file=sys.stderr)

        if not driver.focus(surface):
            print(
                f"No {driver.app_name} app on this machine to show {driver.surface_noun} {worktree.label} in",
                file=sys.stderr,
            )


def list_worktree_references(cwd: Path) -> None:
    """Print every WORKTREE argument open, rename, reset, close, and remove accept, one per line, for shell completion.

    Inside a registered repository, the bare NAMEs of its worktrees come
    first; every registered repository's worktree's ``REPO/NAME`` follows.
    Each repository costs one jj and one jjx call; no worktree's state is read
    and the app is not asked, so this stays fast enough to run on every
    completion request.
    """
    registered = registered_repositories()
    worktrees = _inventory(registered).worktrees
    try:
        repository = current_repository(cwd)
    except WorktreeError:
        prefix = None
    else:
        is_registered = any(is_same_folder(repository.checkout, path) for path in registered)
        prefix = f"{repository.label}/" if is_registered else None

    if prefix is not None:
        for worktree in worktrees:
            name = worktree.label.removeprefix(prefix)
            if name != worktree.label and "/" not in name:
                print(name)
    for worktree in worktrees:
        print(worktree.label)


@dataclass(frozen=True)
class OpenSurface:
    """A surface a worktree is open in, with the driver for its app."""

    driver: SurfaceDriver
    surface: Surface


def open_surfaces(worktree: Worktree, drivers: Sequence[SurfaceDriver]) -> list[OpenSurface]:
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


def surfaces_by_label(drivers: Sequence[SurfaceDriver], worktrees: Sequence[Worktree]) -> dict[str, list[OpenSurface]]:
    """Return the surfaces each of WORKTREES is open in, by label, app by app in DRIVERS order.

    A worktree open nowhere has no entry. An app that fails leaves its
    surfaces out, with a warning, rather than failing the caller.
    """
    surfaces: dict[str, list[OpenSurface]] = {}
    for driver in drivers:
        try:
            found = driver.surfaces_of(worktrees)
        except SurfaceError as error:
            print(f"{PROGRAM}: warning: {driver.app_name} {driver.surface_noun}s unknown: {error}", file=sys.stderr)
            continue
        for label, app_surfaces in found.items():
            surfaces.setdefault(label, []).extend(
                OpenSurface(driver=driver, surface=surface) for surface in app_surfaces
            )
    return surfaces


def collect_rows(drivers: Sequence[SurfaceDriver], worktrees: Sequence[Worktree]) -> list[WorktreeRow]:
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
            state, task, message = ("free" if status.is_free else "busy"), status.task, None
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


def list_worktrees(drivers: Sequence[SurfaceDriver], cwd: Path, *, as_json: bool) -> None:
    """Print every registered repository's worktrees as a table, or as a JSON array of objects with AS_JSON.

    Each object's ``open`` lists where the worktree is open, as the app's key
    and its ID for the surface; an empty list means it is open nowhere. When
    CWD is in a repository that is not registered, stderr says so.
    """
    registered = registered_repositories()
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
                "open": [{"app": entry.driver.app_id, "id": entry.surface.id} for entry in row.surfaces],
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
        apps = [driver.app_name if count == 1 else f"{driver.app_name} ({count})" for driver, count in _per_app(row.surfaces)]
        task = row.error if row.error is not None else row.task
        cells.append((row.worktree.label, row.state, ", ".join(apps) if len(apps) > 0 else "-", task))
    widths = [max(len(cell[column]) for cell in cells) for column in range(3)]
    return [
        ("  ".join(cell.ljust(width) for cell, width in zip(cell_row[:3], widths)) + "  " + cell_row[3]).rstrip()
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
    registered: Sequence[Path],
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
    choices = "".join(f"{row.worktree.label}\t{line}\n" for row, line in zip(rows, lines))
    fzf = os.environ.get("WORKTREES_FZF_PATH", "fzf")
    fzf_command = [
        fzf,
        "--delimiter=\t",
        "--with-nth=2..",
        f"--header={header}",
        f"--prompt={command.capitalize()} worktree> ",
    ]
    try:
        result = subprocess.run(fzf_command, input=choices, stdout=subprocess.PIPE, text=True, check=False)
    except OSError as error:
        raise PickerUnavailableError(f"no WORKTREE given, and fzf could not run to pick one: {error}") from error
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


def close_worktree(worktree: Worktree, drivers: Sequence[SurfaceDriver], *, dry_run: bool) -> None:
    """Close every surface WORKTREE is open in, in every app, ending the programs in them; its folder is left alone.

    A worktree open nowhere is already closed: that is reported, and is no
    failure. Every surface is listed before any closes, and one holding this
    process closes last, so the list is seen and the other surfaces close
    even when close runs inside one of them.
    """
    surfaces = open_surfaces(worktree, drivers)
    if len(surfaces) == 0:
        apps = " or ".join(driver.app_name for driver in drivers)
        print(f"{worktree.label} is not open in {apps}; nothing to close", file=sys.stderr)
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


def rename_worktree(worktree: Worktree, name: str, drivers: Sequence[SurfaceDriver]) -> None:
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
    check_label_fits(worktree.repository_label, name, drivers)
    if name == worktree.name:
        print(f"{worktree.label} already has that name; nothing to rename")
        return
    check_name_unused(name, worktree.path, current_repository(worktree.path))

    new_label = f"{worktree.repository_label}/{name}"
    to_rename: list[OpenSurface] = []
    adopted: list[OpenSurface] = []
    for driver in drivers:
        found = driver.surfaces_of([worktree, Worktree(label=new_label, path=worktree.path)])
        for surface in [*found.get(worktree.label, []), *found.get(new_label, [])]:
            if surface.id == "":
                raise SurfaceError(f"{driver.app_name} listed a {driver.surface_noun} {surface.label} without an ID")
        to_rename.extend(OpenSurface(driver=driver, surface=surface) for surface in found.get(worktree.label, []))
        adopted.extend(OpenSurface(driver=driver, surface=surface) for surface in found.get(new_label, []))

    renamed = rename_workspace(worktree, name)
    done: list[OpenSurface] = []
    failures: list[tuple[OpenSurface, SurfaceError]] = []
    for entry in to_rename:
        try:
            entry.driver.rename(entry.surface, renamed.label)
        except SurfaceError as error:
            failures.append((entry, error))
        else:
            done.append(entry)

    print(_rename_summary(worktree, renamed, done, adopted))
    if len(failures) > 0:
        _ = sys.stdout.flush()
        lines = [
            f"- {entry.driver.app_name} {entry.driver.surface_noun} {entry.surface.id}: {error}\n"
            + f"  rename it with: {entry.driver.rename_command(entry.surface, renamed.label)}"
            for entry, error in failures
        ]
        them = "it" if len(failures) == 1 else "them"
        kept = _joined(_surface_counts([entry for entry, _ in failures]), "and")
        raise WorktreeError(
            f"{kept} kept the label {worktree.label}, "
            + f"which no worktree has now; rename {them} by hand:\n"
            + "\n".join(lines)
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
    return [_count(count, f"{driver.app_name} {driver.surface_noun}") for driver, count in _per_app(surfaces)]


def remove_worktree(worktree: Worktree, drivers: Sequence[SurfaceDriver], *, cwd: Path, dry_run: bool) -> None:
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
            _count(count, f"{driver.app_name} {driver.surface_noun}") for driver, count in _per_app(surfaces)
        )
        them = "it" if len(surfaces) == 1 else "them"
        blockers.append(f"it is open in {places}; close {them} with: worktrees close {worktree.label}")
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
        print(f"This shell's directory was inside {worktree.path}, which is gone; cd elsewhere", file=sys.stderr)


def _per_app(surfaces: Sequence[OpenSurface]) -> list[tuple[SurfaceDriver, int]]:
    """Count SURFACES per app, in the order the apps first appear."""
    counts: dict[str, tuple[SurfaceDriver, int]] = {}
    for entry in surfaces:
        driver, count = counts.get(entry.driver.app_id, (entry.driver, 0))
        counts[entry.driver.app_id] = (driver, count + 1)
    return list(counts.values())


def _count(number: int, noun: str) -> str:
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"


def _refusal(command: str, worktree: Worktree, blockers: Sequence[str]) -> WorktreeError:
    """The error for COMMAND refusing WORKTREE for BLOCKERS, each a reason with how to clear it."""
    reasons = "\n".join(f"- {blocker}" for blocker in blockers)
    return WorktreeError(
        f"refusing to {command} {worktree.label}:\n{reasons}\nthen run again: worktrees {command} {worktree.label}"
    )


def _processes_blocker(processes: Sequence[Process]) -> str:
    """Describe the PROCESSES running in a worktree's folder, with how to end them."""
    listing = "\n".join(f"    {process.pid}  {process.command}  {process.cwd}" for process in processes)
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


def add_repository(path: str | None, cwd: Path) -> None:
    """Register the repository PATH is in, or CWD is in without PATH, by its main checkout.

    PATH may be the main checkout, one of its worktrees, or a folder inside
    either, relative to CWD or starting with ``~``. Registering a registered
    repository says so and succeeds. Raises WorktreeError when the folder is
    missing or outside a jj repository.
    """
    folder = cwd if path is None else cwd / Path(path).expanduser()
    if not folder.is_dir():
        raise WorktreeError(f"no folder {path}; give a folder in the repository to register")
    try:
        checkout = main_checkout(folder)
    except RepositoryNotFoundError:
        raise WorktreeError(
            f"{display_path(folder)} is not in a jj repository; run worktrees repo add inside the repository, or give its path"
        ) from None

    if register(checkout):
        print(f"Registered {display_path(checkout)}, so its worktrees are managed")
    else:
        print(f"{display_path(checkout)} is already registered")


def remove_repository(path: str | None, cwd: Path, drivers: Sequence[SurfaceDriver]) -> None:
    """Unregister the repository PATH names, or CWD is in without PATH, leaving its worktrees and their surfaces as they are.

    PATH is a registered main checkout as ``repo list`` prints it, which
    need not exist any more, or a folder in a registered repository. The
    worktrees the repository still has are listed, with the surfaces each is
    open in, since they then disappear from every other command, followed by
    the command that manages them again. Raises WorktreeError when the
    repository is not registered.
    """
    checkout = _registered_checkout(path, cwd)
    try:
        worktrees = repository_worktrees(checkout)
    except WorktreeError:
        # A checkout that is gone, or no longer a repository, has no worktrees to list.
        worktrees: list[Worktree] = []
    surfaces = surfaces_by_label(drivers, worktrees)

    _ = unregister(checkout)
    print(f"Unregistered {display_path(checkout)}")
    if len(worktrees) == 0:
        return

    if len(worktrees) == 1:
        print("Its worktree is no longer managed; it stays on disk with its work:")
    else:
        print(f"Its {len(worktrees)} worktrees are no longer managed; they stay on disk with their work:")
    for worktree in worktrees:
        open_in = surfaces.get(worktree.label, [])
        line = f"  {worktree.label}  {worktree.path}"
        if len(open_in) > 0:
            places = " and ".join(
                _count(count, f"{driver.app_name} {driver.surface_noun}") for driver, count in _per_app(open_in)
            )
            line += f"  (open in {places}, which {'stays' if len(open_in) == 1 else 'stay'} open)"
        print(line)
    them = "it" if len(worktrees) == 1 else "them"
    print(f"To manage {them} again, run: worktrees repo add {shlex.quote(str(checkout))}")


def _registered_checkout(path: str | None, cwd: Path) -> Path:
    """Return the registered main checkout PATH names, or the one of the repository CWD is in without PATH.

    Raises WorktreeError when it names no registered repository.
    """
    registered = registered_repositories()
    if path is None:
        try:
            target = main_checkout(cwd)
        except RepositoryNotFoundError:
            raise WorktreeError(
                "not in a jj repository; give the path of a registered repository, as worktrees repo list prints it"
            ) from None
    else:
        target = cwd / Path(path).expanduser()

    candidates = [target]
    if path is not None and target.is_dir():
        # A folder inside the repository, such as one of its worktrees, names its main checkout.
        try:
            candidates.append(main_checkout(target))
        except RepositoryNotFoundError:
            pass
    for candidate in candidates:
        for checkout in registered:
            if is_same_folder(checkout, candidate):
                return checkout
    raise WorktreeError(f"{display_path(target)} is not registered; see the registered repositories with: worktrees repo list")


def list_repositories() -> None:
    """Print each registered main checkout, one per line, with ``~`` expanded; stderr says when there are none."""
    repositories = registered_repositories()
    if len(repositories) == 0:
        print("No repositories registered; register one with: worktrees repo add", file=sys.stderr)
    for checkout in repositories:
        print(checkout)
