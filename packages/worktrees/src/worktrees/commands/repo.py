"""repo: add, rename, remove, list, and migrate the registered repositories."""

from __future__ import annotations

import shlex
import sys
from collections.abc import Callable, Sequence
from pathlib import Path

from worktrees.labels import check_label_fits, label_limit_message
from worktrees.listing import unreadable_warning
from worktrees.messages import PROGRAM, counted_noun, joined
from worktrees.registry import (
    editing_registry,
    old_registry_path,
    read_old_registry,
    registered_repositories,
    registry_path,
    write_converted_registry,
)
from worktrees.relabel import (
    Relabel,
    check_surface_ids,
    hand_relabel_lines,
    relabel_surfaces,
)
from worktrees.surfaces import (
    LabelLimitBreach,
    NoWindowError,
    OpenSurface,
    Surface,
    SurfaceDriver,
    SurfaceError,
    label_limit_breach,
    surface_counts,
    surfaces_by_label,
    surfaces_per_app,
)
from worktrees.worktree import (
    Repository,
    RepositoryNotFoundError,
    UnreadableRepository,
    Worktree,
    WorktreeError,
    discover_worktrees,
    display_path,
    follows_name_rule,
    main_checkout,
    path_based_repository_label,
    registered_repository_at,
    repository_worktrees,
)


def add_repository(
    path: str | None, name: str | None, cwd: Path, drivers: Sequence[SurfaceDriver]
) -> None:
    """Register the repository PATH is in, or CWD is in without PATH, under NAME.

    Registering follows register_repository's rules. PATH may be the main
    checkout, one of its worktrees, or a folder inside either, relative to CWD
    or starting with ``~``. NAME defaults to the main checkout's folder name.
    What happened is printed: registering a repository already registered under
    NAME, or without NAME, says so and succeeds. Raises WorktreeError when the
    folder is missing or outside a jj repository, and when register_repository
    refuses.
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
    """Register the main checkout CHECKOUT under REQUESTED_NAME.

    Without REQUESTED_NAME, it is registered under its folder name. Returns the
    registered repository and a line saying what happened. Under the registry's
    lock, NEW_WORKTREE_NAME, the name of a worktree new is about to create, is
    checked first when given: a label ``<name>/NEW_WORKTREE_NAME`` longer than
    one of DRIVERS' apps accepts is refused with check_label_fits's message,
    measured with the name CHECKOUT is, or is to be, registered under. Then
    these rules apply in order:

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
    """Rename REGISTERED repository OLD to NEW, then relabel its worktrees' surfaces.

    Every surface of its worktrees is relabelled, in every app in DRIVERS. The
    registry entry keeps its position, path, and other fields; no folder moves.
    A surface labelled ``OLD/<worktree name>`` is relabelled
    ``NEW/<worktree name>`` in place, and one already labelled so is left as it
    is and counted with them. NEW equal to OLD changes nothing.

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
        # A label grows with its worktree's name, so the longest name breaks a
        # limit whenever any does.
        longest = max(worktrees, key=lambda worktree: len(worktree.name.encode()))
        breach = label_limit_breach(f"{new}/{longest.name}", drivers)
        if breach is not None:
            raise WorktreeError(_repository_name_limit_message(breach, longest))

    # Every app is listed, and its surfaces checked for IDs, before the
    # registry changes, so a refusal changes nothing.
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
        summary += ", with " + joined(surface_counts(counted), "and")
    else:
        summary += "; no session or space was renamed"
    print(summary)
    if len(failures) > 0:
        _ = sys.stdout.flush()
        them = "it" if len(failures) == 1 else "them"
        unrenamed = joined(
            surface_counts([relabel.entry for relabel, _ in failures]), "and"
        )
        raise WorktreeError(
            f"{unrenamed} kept a label under {old}/, which no worktree has now; rename {them} by hand:\n"
            + hand_relabel_lines(failures)
        )


def _repository_worktrees_to_relabel(repository: Repository) -> list[Worktree]:
    """Return REPOSITORY's worktrees, none when its folder is gone.

    Raises WorktreeError when the worktrees of its existing folder cannot be
    listed.
    """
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
    """List each of WORKTREES' surfaces to relabel for repository name NEW.

    Those already labelled for NEW are listed too; both go app by app in
    DRIVERS order. Raises SurfaceError when an app cannot be listed or lists a
    surface without an ID. With no worktrees, no app is asked.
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
        check_surface_ids(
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
    """Say that a repository name makes BREACH's label too long, and how long it may be.

    BREACH's label is WORKTREE's under the new repository name, and the length
    the name may have is counted in UTF-8 bytes. When WORKTREE's own name fills
    the limit, no repository name fits, and the message says to rename the
    worktree first instead.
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
    """Unregister the REGISTERED repository REFERENCE names, or CWD is in without it.

    Its worktrees and their surfaces are left as they are. REFERENCE is a
    registered name, tried first, or a registered main checkout as
    ``repo list`` prints it, which need not exist any more, or a folder in a
    registered repository. The worktrees the repository still has are listed,
    with the surfaces each is open in, since they then disappear from every
    other command, followed by the command that manages them again under the
    same labels. Raises WorktreeError when the repository is not registered.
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
                counted_noun(count, f"{driver.app_name} {driver.surface_noun}")
                for driver, count in surfaces_per_app(open_in)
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
    """Return the REGISTERED repository REFERENCE names, or CWD is in without it.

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
        # A folder inside the repository, such as one of its worktrees, names
        # its main checkout.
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
    """Print each REGISTERED repository's name and main checkout in aligned columns.

    The main checkout is printed with ``~`` expanded. With NAMES_ONLY, only the
    names are printed, one per line, for scripts. stderr says when there are
    none.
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
    """Convert the old plain registry to repositories.json, then relabel surfaces.

    Relabelling moves surfaces from path-based labels to registry names.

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
    warnings = [unreadable_warning(unreadable) for unreadable in inventory.unreadable]
    path_based = _worktrees_by_path_based_label(
        repositories, inventory.worktrees, warnings
    )
    # Conversion warns about every worktree whose label breaks a limit; later
    # runs only about those it then does not relabel.
    breaching: list[Worktree] = []
    if is_converting:
        breaching = [
            worktree
            for worktree in inventory.worktrees
            if label_limit_breach(worktree.label, drivers) is not None
        ]

    # Every app is listed before anything is relabelled, so a surface is
    # relabelled by its ID even after another took its old label.
    listed, not_checked = _surfaces_by_path_based_label(drivers, path_based)
    current = {worktree.label: worktree for worktree in inventory.worktrees}
    relabels: list[Relabel] = []
    left: dict[str, list[OpenSurface]] = {}
    for driver, found in listed:
        check_surface_ids(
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
            limit_message = label_limit_message(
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
        kept = joined(surface_counts([relabel.entry for relabel, _ in failures]), "and")
        raise WorktreeError(
            f"{kept} kept a path-based label; rename {them} by hand:\n"
            + hand_relabel_lines(failures)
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
            # A missing window's own message ends by saying to run again, which
            # this line says already.
            reason = (
                "no window is open" if isinstance(error, NoWindowError) else str(error)
            )
            not_checked.append(
                f"{PROGRAM}: {driver.app_name} not checked: {reason}; "
                + f"run worktrees repo migrate again to relabel its {driver.surface_noun}s"
            )
    return listed, not_checked


def _converted_repositories(checkouts: Sequence[Path]) -> list[Repository]:
    """Name each of CHECKOUTS as conversion registers them.

    CHECKOUTS are the old registry's main checkouts, in order. Each is named
    after its folder, or ``<parent folder>-<folder>`` when an earlier one took
    that name. Raises WorktreeError, naming every checkout that cannot be named
    so, when a name breaks the NAME rule or is still taken.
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
    """Return each of WORKTREES whose path-based label differs from its label.

    WORKTREES are of REPOSITORIES, and the result keys each by that path-based
    label. A repository whose path-based REPO jjx cannot report is skipped,
    with a warning appended to WARNINGS.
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
                    unreadable_warning(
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
    """Say that ENTRIES, carrying LABEL, are left to OWNER, whose label it is.

    LABEL is OTHER's path-based label too. The report gives the commands that
    relabel them for OTHER, in case they were meant for it.
    """
    counts = joined(surface_counts(entries), "and")
    commands = "\n".join(
        f"  {entry.driver.rename_command(entry.surface, other.label)}"
        for entry in entries
    )
    return (
        f"{PROGRAM}: left {counts} labelled {label} to worktree {owner.label} at {display_path(owner.path)}, "
        + f"whose label it is; if meant for worktree {other.label} at {display_path(other.path)}, "
        + f"whose old path-based label it was, relabel by hand:\n{commands}"
    )
