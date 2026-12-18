"""The margin command: review local Markdown files as rendered pages."""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import webbrowser
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, cast

from margin.comments import CommentError, CommentStore
from margin.prompt import compose_prompt
from margin.repository import repository_root
from margin.server import serve

# The package wrapper sets this to the Mermaid bundle it ships.
_MERMAID_SCRIPT_ENV = "MARGIN_MERMAID_JS"
# Set in every shell a Rex terminal runs.
_REX_BLOCK_ENV = "REX_BLOCK"
_REX_OPEN_TIMEOUT_SECONDS = 30


Command = Literal["open", "serve", "prompt"]


@dataclass(frozen=True)
class Args:
    command: Command
    document: Path


def create_parser() -> argparse.ArgumentParser:
    """Build margin's argument parser."""
    parser = argparse.ArgumentParser(
        prog="margin",
        description="Review local Markdown files as rendered pages.",
    )
    commands = parser.add_subparsers(dest="command", metavar="COMMAND", required=True)

    for command, summary in (
        ("open", "serve a file locally and open it in the browser"),
        ("serve", "serve a file locally without opening a browser"),
    ):
        server_command = commands.add_parser(
            command,
            help=summary,
            description=(
                f"{summary.capitalize()}. Print the URL and serve until Ctrl-C. "
                "Render Markdown with Mermaid diagrams and relative attachments. "
                "Serve other files as they are, with their scripts blocked. "
                "Comments on Markdown passages are kept in the repository's "
                "ignored .agent/margin store, or under $XDG_STATE_HOME/margin "
                "outside a repository."
            ),
        )
        _ = server_command.add_argument(
            "document",
            metavar="FILE",
            type=Path,
            help="file to serve, usually Markdown",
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
        metavar="FILE",
        type=Path,
        help="Markdown file whose comments to print",
    )
    return parser


def completion_parser() -> argparse.ArgumentParser:
    """Return the parser margin parses with, with completion sources.

    argparse-completions calls this at build time; margin never imports
    argparse_completions when it runs.
    """
    from argparse_completions import Files, argument, complete_with

    parser = create_parser()
    for command in ("open", "serve", "prompt"):
        complete_with(argument(parser, command, "document"), Files())
    return parser


def main() -> int:
    """Run the margin subcommand named on the command line."""
    parser = create_parser()
    namespace = parser.parse_args()
    args = Args(
        command=cast(Command, namespace.command),
        document=cast(Path, namespace.document),
    )

    if not args.document.is_file():
        parser.error(f"{args.document} is not a file")

    match args.command:
        case "open":
            return _serve(args.document, on_ready=_announce_and_open)
        case "serve":
            return _serve(args.document, on_ready=_announce)
        case "prompt":
            return _prompt(args.document)


def _serve(document: Path, *, on_ready: Callable[[str], None]) -> int:
    mermaid_script = os.environ.get(_MERMAID_SCRIPT_ENV)
    if mermaid_script is None or mermaid_script == "":
        print(f"margin: {_MERMAID_SCRIPT_ENV} is not set", file=sys.stderr)
        return 1

    # The enclosing repository, so links to files elsewhere in it work.
    repository = repository_root(document)
    root = document.resolve().parent if repository is None else repository
    try:
        serve(
            root,
            document,
            mermaid_script=Path(mermaid_script),
            comments=CommentStore(document),
            on_ready=on_ready,
        )
    except KeyboardInterrupt:
        pass
    return 0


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


def _announce(url: str) -> None:
    # The URL goes to stdout alone, so a caller can read it.
    print(url, flush=True)
    print("margin: serving until Ctrl-C", file=sys.stderr, flush=True)


def _announce_and_open(url: str) -> None:
    _announce(url)
    if not _open_in_browser(url):
        print("margin: could not open a browser; open the URL above", file=sys.stderr)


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
