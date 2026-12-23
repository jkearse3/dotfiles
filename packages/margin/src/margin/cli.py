"""The margin command: review local Markdown files as rendered pages."""

from __future__ import annotations

import argparse
import os
import re
import shutil
import subprocess
import sys
import webbrowser
from collections.abc import Sequence
from pathlib import Path
from typing import cast

from margin.comments import CommentError, CommentStore
from margin.picker import PickerError, pick_documents
from margin.prompt import compose_prompt
from margin.service import ServiceError, request

# Set in every shell a Rex terminal runs.
_REX_BLOCK_ENV = "REX_BLOCK"
_REX_OPEN_TIMEOUT_SECONDS = 30
_TARGET_HELP = "file path or active ID from margin list (e.g. @7). Use ./@7 for a literal filename."


def _target(value: str) -> str | Path:
    """Recognize IDs before Path strips the explicit ./ prefix."""
    return value if re.fullmatch(r"@[0-9]+", value) is not None else Path(value)


def create_parser() -> argparse.ArgumentParser:
    """Build margin's argument parser."""
    parser = argparse.ArgumentParser(
        prog="margin",
        description="Review local Markdown files as rendered pages.",
    )
    commands = parser.add_subparsers(dest="command", metavar="COMMAND", required=True)

    for command, summary in (
        ("open", "open a file or the active document list in the browser"),
        ("serve", "serve a file locally without opening a browser"),
    ):
        server_command = commands.add_parser(
            command,
            help=summary,
            description=(
                f"{summary.capitalize()}. Print the URL and exit. The shared server stays running. "
                "Render Markdown with Mermaid diagrams and relative attachments. "
                "Serve other files as they are, with their scripts blocked. "
                "Comments on Markdown passages are kept in the repository's "
                "ignored .agent/margin store, or under $XDG_STATE_HOME/margin "
                "outside a repository."
            ),
        )
        _ = server_command.add_argument(
            "document",
            metavar="FILE|@ID" if command == "open" else "FILE",
            nargs="?" if command == "open" else None,
            type=_target if command == "open" else Path,
            help=_TARGET_HELP
            if command == "open"
            else "file to serve, usually Markdown",
        )

    listing = commands.add_parser(
        "list",
        allow_abbrev=False,
        help="list active documents by ID, title and location",
        description="IDs last for the life of the server. Use margin open @7, margin prompt @7 or margin close @7 @8.",
    )
    _ = listing.add_argument(
        "--long", action="store_true", help="show full paths and browser URLs"
    )
    _ = listing.add_argument(
        "--complete-ids", action="store_true", help=argparse.SUPPRESS
    )
    close = commands.add_parser(
        "close",
        help="retire files' links without deleting the files",
        description=(
            "Retire the link of each file given, without deleting the file. "
            "One that cannot be closed is reported and the rest still close. "
            "With none given, pick one or more in fzf."
        ),
    )
    _ = close.add_argument(
        "documents",
        metavar="FILE|@ID",
        nargs="*",
        type=_target,
        help=f"{_TARGET_HELP} Omit to pick with fzf.",
    )
    _ = commands.add_parser("status", help="show server status and the document count")
    stop = commands.add_parser(
        "stop", allow_abbrev=False, help="stop the shared server when empty"
    )
    _ = stop.add_argument(
        "--force", action="store_true", help="dismiss all documents before stopping"
    )

    prompt_command = commands.add_parser(
        "prompt",
        help="print a file's open comments as one message for an agent",
        description=(
            "Print the open comments on a Markdown file as one Markdown "
            "message: the file's path, then each comment with its line and "
            "the passage it quotes. Prints nothing to stdout when no comment "
            "is open."
        ),
    )
    _ = prompt_command.add_argument(
        "document",
        metavar="FILE|@ID",
        type=_target,
        help=_TARGET_HELP,
    )
    return parser


def completion_parser() -> argparse.ArgumentParser:
    """Return the parser margin parses with, with completion sources.

    argparse-completions calls this at build time; margin never imports
    argparse_completions when it runs.
    """
    from argparse_completions import Files, Lines, argument, complete_with

    parser = create_parser()
    complete_with(argument(parser, "serve", "document"), Files())
    ids = Lines(("margin", "list", "--complete-ids"))
    for command, name in (
        ("open", "document"),
        ("prompt", "document"),
        ("close", "documents"),
    ):
        complete_with(argument(parser, command, name), Files(), ids)
    return parser


def main() -> int:
    """Run the margin subcommand named on the command line."""
    parser = create_parser()
    namespace = parser.parse_args()
    command = cast(str, namespace.command)
    try:
        if command == "list":
            if cast(bool, namespace.complete_ids):
                listing = request("completions")
            elif cast(bool, namespace.long):
                listing = request("list")
            else:
                listing = request("list", str(shutil.get_terminal_size().columns))
            if listing != "":
                print(listing)
        elif command == "close":
            targets = cast(list[str | Path], namespace.documents)
            if len(targets) > 0:
                return _close(targets)
            picked = pick_documents()
            if picked is None:
                print("margin: no active documents", file=sys.stderr)
                return 0
            return _close(picked)
        elif command == "status":
            print(request("status"))
        elif command == "stop":
            print(request("force-stop" if cast(bool, namespace.force) else "stop"))
        else:
            document = cast(str | Path | None, namespace.document)
            if document is None:
                url = request("index")
            elif isinstance(document, str):
                if command == "prompt":
                    return _prompt(Path(request("prompt-id", document)))
                url = request("open-id", document)
            else:
                if not document.is_file():
                    parser.error(f"{document} is not a file")
                if command == "prompt":
                    return _prompt(document)
                url = request("serve", document.resolve())
            # Only the URL goes to stdout. Use the calling terminal's opener.
            print(url, flush=True)
            if command == "open" and not _open_in_browser(url):
                print(
                    "margin: could not open a browser; open the URL above",
                    file=sys.stderr,
                )
    except (OSError, PickerError, ServiceError) as error:
        print(f"margin: {error}", file=sys.stderr)
        return 1
    return 0


def _close(targets: Sequence[str | Path]) -> int:
    """Close every target it can, reporting each failure; 1 when any failed."""
    status = 0
    # A target repeated on the command line is closed once, not reported missing.
    for target in dict.fromkeys(targets):
        try:
            if isinstance(target, str):
                _ = request("close-id", target)
            else:
                _ = request("close", target.absolute())
        except ServiceError as error:
            print(f"margin: {error}", file=sys.stderr)
            status = 1
    return status


def _prompt(document: Path) -> int:
    try:
        comments = CommentStore(document).comments(document)
    except CommentError as error:
        print(f"margin: {error}", file=sys.stderr)
        return 1

    message = compose_prompt(document, comments)
    if message == "":
        print(f"margin: no open comments on {document}", file=sys.stderr)
        return 0
    _ = sys.stdout.write(message)
    return 0


def _open_in_browser(url: str) -> bool:
    # Rex terminals set $BROWSER to its opener, which forwards the localhost
    # link when Rex runs on another machine; shells an agent runs inside Rex
    # lack $BROWSER but have $REX_BLOCK, so they open through `rex open`.
    has_browser = os.environ.get("BROWSER", "") != ""
    if not has_browser and os.environ.get(_REX_BLOCK_ENV, "") != "":
        return _open_with_rex(url)
    return webbrowser.open(url)


def _open_with_rex(url: str) -> bool:
    try:
        # Its output goes to stderr, so stdout keeps only the URL; the timeout
        # keeps a stuck opener from holding back the server.
        completed = subprocess.run(
            ["rex", "open", url],
            stdout=sys.stderr,
            check=False,
            timeout=_REX_OPEN_TIMEOUT_SECONDS,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False
    return completed.returncode == 0
