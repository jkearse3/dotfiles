"""Interactive bookmark, change, and worktree selection workflows."""

from __future__ import annotations

import argparse
import subprocess
import sys
from collections.abc import Callable, Sequence
from typing import cast

from .process import capture_text, run_status
from .revsets import bookmark_revset, decode_json_string, exact_string_pattern


_BOOKMARK_CANDIDATE_TEMPLATE = (
    'if(!remote, json(name) ++ "\\t" ++ '
    'if(self.conflict(), "conflicted\\tconflicted\\tconflicted bookmark", '
    'self.normal_target().change_id().short(8) ++ "\\t" ++ '
    'self.normal_target().commit_id().short(8) ++ "\\t" ++ '
    'self.normal_target().description().first_line()) ++ "\\n")'
)


PUSH_SELECTOR_OPTIONS = {
    "-b",
    "--bookmark",
    "-t",
    "--tag",
    "--all",
    "--tracked",
    "--deleted",
    "-r",
    "--revision",
    "-c",
    "--change",
    "--named",
}


class InteractiveCommandError(Exception):
    """A user-facing failure to launch an interactive workflow dependency."""


def _report_launch_error(operation: Callable[[], int], *, prog: str) -> int:
    """Run OPERATION and report dependency launch failures for PROG."""
    try:
        return operation()
    except InteractiveCommandError as error:
        print(f"{prog}: {error}", file=sys.stderr)
        return 1


def _run(
    command: Sequence[str], *, stdin: str | None = None
) -> subprocess.CompletedProcess[str]:
    """Run COMMAND with inherited stderr and captured stdout."""
    return capture_text(command, error_type=InteractiveCommandError, stdin=stdin)


def _local_bookmarks() -> tuple[int, list[str]]:
    result = _run(
        [
            "jj",
            "bookmark",
            "list",
            "--color=never",
            "--template",
            'if(!remote, json(name) ++ "\\n")',
        ]
    )
    bookmarks = [
        decode_json_string(
            line, error_type=InteractiveCommandError, context="bookmark name"
        )
        for line in result.stdout.splitlines()
        if line != ""
    ]
    return result.returncode, bookmarks


def _local_bookmark_candidates() -> tuple[int, list[str]]:
    """List aligned fzf rows with hidden bookmark names and revision metadata."""
    result = _run(
        [
            "jj",
            "bookmark",
            "list",
            "--color=never",
            "--template",
            _BOOKMARK_CANDIDATE_TEMPLATE,
        ]
    )
    if result.returncode != 0:
        return result.returncode, []

    rows = [line for line in result.stdout.split("\n") if line != ""]
    records = []
    for row in rows:
        encoded_name, change_id, commit_id, description = row.split("\t", 3)
        name = decode_json_string(
            encoded_name,
            error_type=InteractiveCommandError,
            context="bookmark name",
        )
        records.append((encoded_name, name, change_id, commit_id, description))

    name_width = max((len(name) for _, name, _, _, _ in records), default=0)
    candidates = [
        f"{encoded_name}\t{name:<{name_width}}  {change_id}  {commit_id}  {description}"
        for encoded_name, name, change_id, commit_id, description in records
    ]
    return result.returncode, candidates


def _is_push_selector(argument: str) -> bool:
    option = argument.split("=", 1)[0]
    if option in PUSH_SELECTOR_OPTIONS:
        return True
    return any(
        option.startswith(short) and option != short
        for short in ("-b", "-t", "-r", "-c")
    )


def create_push_completion_parser(prog: str) -> argparse.ArgumentParser:
    """Describe the ``jj git push`` options bookmark push forwards, for completion.

    bookmark push forwards its arguments to jj unparsed, so it never parses
    with this; shell completion offers these options. Selector options are
    left out, since push selects the bookmarks itself.
    """
    parser = argparse.ArgumentParser(prog=prog)
    _ = parser.add_argument("--remote", metavar="REMOTE", help="Remote to push to")
    for option, help_text in (
        ("--allow-empty-description", "Allow empty descriptions"),
        ("--allow-private", "Allow private commits"),
        ("--allow-conflicts", "Allow conflicted commits"),
        ("--dry-run", "Show changes without pushing"),
    ):
        _ = parser.add_argument(option, action="store_true", help=help_text)
    _ = parser.add_argument("-o", "--option", metavar="OPTION", help="Git push option")
    _ = parser.add_argument(
        "-R", "--repository", metavar="REPOSITORY", help="Repository path"
    )
    for option, help_text in (
        ("--ignore-working-copy", "Do not snapshot the working copy"),
        ("--no-integrate-operation", "Do not integrate the operation"),
        ("--ignore-immutable", "Allow rewriting immutable commits"),
    ):
        _ = parser.add_argument(option, action="store_true", help=help_text)
    _ = parser.add_argument(
        "--at-operation", "--at-op", metavar="OPERATION", help="Operation to load"
    )
    _ = parser.add_argument("--debug", action="store_true", help="Enable debug logging")
    _ = parser.add_argument(
        "--color",
        choices=("always", "never", "debug", "auto"),
        metavar="WHEN",
        help="Color mode",
    )
    _ = parser.add_argument(
        "--quiet", action="store_true", help="Silence non-primary output"
    )
    _ = parser.add_argument("--no-pager", action="store_true", help="Disable the pager")
    _ = parser.add_argument(
        "--config", metavar="NAME=VALUE", help="Additional configuration"
    )
    _ = parser.add_argument(
        "--config-file", metavar="PATH", help="Additional configuration file"
    )
    return parser


def bookmark_push(arguments: Sequence[str], *, prog: str) -> int:
    """Select local bookmarks and push them with forwarded jj options."""
    return _report_launch_error(
        lambda: _bookmark_push(arguments, prog=prog),
        prog=prog,
    )


def _bookmark_push(arguments: Sequence[str], *, prog: str) -> int:
    """Select local bookmarks and push them with forwarded jj options."""
    if arguments in (["-h"], ["--help"]):
        print(f"usage: {prog} [<jj-git-push-option>...]")
        return 0
    for argument in arguments:
        if _is_push_selector(argument):
            print(
                f"{prog}: push selector option is not supported: {argument}",
                file=sys.stderr,
            )
            return 2

    status, bookmarks = _local_bookmarks()
    if status != 0:
        print(f"{prog}: failed to list bookmarks", file=sys.stderr)
        return 1
    if len(bookmarks) == 0:
        return 0

    picker = _run(
        ["fzf", "--multi", "--prompt=Bookmarks to push> "],
        stdin="\n".join(bookmarks) + "\n",
    )
    if picker.returncode in {1, 130}:
        return 0
    if picker.returncode != 0:
        return picker.returncode
    selection = [line for line in picker.stdout.splitlines() if line != ""]
    if len(selection) == 0:
        return 0

    bookmark_arguments = [
        item
        for bookmark in selection
        for item in ("--bookmark", exact_string_pattern(bookmark))
    ]
    return run_status(
        ["jj", "git", "push", *arguments, *bookmark_arguments],
        error_type=InteractiveCommandError,
    )


def bookmark_rebase(arguments: Sequence[str], *, prog: str) -> int:
    """Select local bookmarks and rebase them onto one destination."""
    return _report_launch_error(
        lambda: _bookmark_rebase(arguments, prog=prog),
        prog=prog,
    )


def create_rebase_parser(prog: str) -> argparse.ArgumentParser:
    """Create the interactive bookmark rebase's argument parser."""
    parser = argparse.ArgumentParser(prog=prog)
    _ = parser.add_argument("destination", nargs="?", metavar="DESTINATION")
    return parser


def _bookmark_rebase(arguments: Sequence[str], *, prog: str) -> int:
    """Select local bookmarks and rebase them onto one destination."""
    namespace = create_rebase_parser(prog).parse_args(arguments)

    status, bookmarks = _local_bookmarks()
    if status != 0:
        print(f"{prog}: failed to list bookmarks", file=sys.stderr)
        return 1
    if len(bookmarks) == 0:
        return 0

    destination = cast("str | None", namespace.destination)
    candidates = bookmarks
    header = "Mark the bookmarks to rebase (Tab), then Enter"
    if destination is None:
        picker = _run(
            [
                "fzf",
                "--prompt=Destination> ",
                "--header=Step 1 of 2: choose the bookmark to rebase onto",
            ],
            stdin="\n".join(bookmarks) + "\n",
        )
        if picker.returncode in {1, 130}:
            return 0
        if picker.returncode != 0:
            return picker.returncode
        selected_lines = picker.stdout.splitlines()
        destination_bookmark = selected_lines[0] if len(selected_lines) != 0 else ""
        if destination_bookmark == "":
            return 0
        destination = bookmark_revset(destination_bookmark)
        candidates = [
            bookmark for bookmark in bookmarks if bookmark != destination_bookmark
        ]
        header = "Step 2 of 2: mark the bookmarks to rebase (Tab), then Enter"
    if len(candidates) == 0:
        return 0

    picker = _run(
        [
            "fzf",
            "--multi",
            f"--prompt=Rebase onto {destination}> ",
            f"--header={header}",
        ],
        stdin="\n".join(candidates) + "\n",
    )
    if picker.returncode in {1, 130}:
        return 0
    if picker.returncode != 0:
        return picker.returncode
    selection = [line for line in picker.stdout.splitlines() if line != ""]
    if len(selection) == 0:
        return 0

    branches = [
        item
        for bookmark in selection
        for item in ("--branch", bookmark_revset(bookmark))
    ]
    return run_status(
        ["jj", "rebase", "--destination", destination, *branches],
        error_type=InteractiveCommandError,
    )


def bookmark_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print local bookmark names, one per line."""
    return _report_launch_error(
        lambda: _bookmark_select(arguments, prog=prog),
        prog=prog,
    )


def _bookmark_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print local bookmark names, one per line."""
    _ = argparse.ArgumentParser(prog=prog).parse_args(arguments)
    status, candidates = _local_bookmark_candidates()
    if status != 0:
        print(f"{prog}: failed to list bookmarks", file=sys.stderr)
        return 1
    if len(candidates) == 0:
        return 0

    picker = _run(
        [
            "fzf",
            "--multi",
            "--delimiter=\\t",
            "--with-nth=2",
            "--prompt=Bookmark / revision> ",
        ],
        stdin="\n".join(candidates) + "\n",
    )
    if picker.returncode in {1, 130}:
        return 0
    if picker.returncode != 0:
        return picker.returncode

    selection = [line for line in picker.stdout.split("\n") if line != ""]
    bookmarks = [
        decode_json_string(
            line.partition("\t")[0],
            error_type=InteractiveCommandError,
            context="selected bookmark name",
        )
        for line in selection
    ]
    if len(bookmarks) != 0:
        print("\n".join(bookmarks))
    return 0


def change_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print one jj change ID."""
    return _report_launch_error(
        lambda: _change_select(arguments, prog=prog),
        prog=prog,
    )


def _change_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print one jj change ID."""
    _ = argparse.ArgumentParser(prog=prog).parse_args(arguments)
    result = _run(
        [
            "jj",
            "log",
            "--no-graph",
            "-T",
            'change_id.shortest() ++ "\\t" ++ description.first_line() ++ " " ++ bookmarks.join("  ") ++ "\\n"',
            "--color",
            "always",
        ]
    )
    if result.returncode != 0:
        print("select command failed", file=sys.stderr)
        return 1
    if result.stdout == "":
        return 0
    picker = _run(["fzf", "--ansi"], stdin=result.stdout)
    if picker.returncode in {1, 130}:
        return 0
    if picker.returncode != 0:
        return picker.returncode
    change_id = picker.stdout.partition("\t")[0].strip()
    if change_id != "":
        print(change_id)
    return 0


def worktree_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print one registered Git worktree path."""
    return _report_launch_error(
        lambda: _worktree_select(arguments, prog=prog),
        prog=prog,
    )


def _worktree_select(arguments: Sequence[str], *, prog: str) -> int:
    """Select and print one registered Git worktree path."""
    _ = argparse.ArgumentParser(prog=prog).parse_args(arguments)
    result = _run(["git", "worktree", "list", "--porcelain", "-z"])
    if result.returncode != 0:
        print(f"{prog}: failed to list worktrees", file=sys.stderr)
        return 1

    # Porcelain records are NUL-terminated attribute fields; each worktree
    # starts with a `worktree <path>` field.
    paths = [
        field.removeprefix("worktree ")
        for field in result.stdout.split("\0")
        if field.startswith("worktree ")
    ]
    if len(paths) == 0:
        return 0

    picker = _run(
        ["fzf", "--read0", "--prompt=Worktree> ", "--select-1", "--exit-0"],
        stdin="\0".join(paths) + "\0",
    )
    if picker.returncode in {1, 130}:
        return 0
    if picker.returncode != 0:
        return picker.returncode
    path = picker.stdout.removesuffix("\n")
    if path != "":
        print(path)
    return 0
