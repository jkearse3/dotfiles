"""The margin command: open a local Markdown file as a rendered page."""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import webbrowser
from dataclasses import dataclass
from pathlib import Path
from typing import cast

from margin.server import serve

# The package wrapper sets this to the Mermaid bundle it ships.
_MERMAID_SCRIPT_ENV = "MARGIN_MERMAID_JS"
# Set in every shell a Rex terminal runs.
_REX_BLOCK_ENV = "REX_BLOCK"
_REX_OPEN_TIMEOUT_SECONDS = 30


@dataclass(frozen=True)
class Args:
    document: Path


def create_parser() -> argparse.ArgumentParser:
    """Build margin's argument parser."""
    parser = argparse.ArgumentParser(
        prog="margin",
        description="Review local Markdown files as rendered pages.",
    )
    commands = parser.add_subparsers(dest="command", metavar="COMMAND", required=True)

    open_command = commands.add_parser(
        "open",
        help="open a Markdown file as a rendered page, or serve another local page",
        description=(
            "Open a Markdown file as a rendered page in the browser, with its "
            "Mermaid diagrams and relative attachments, served locally until "
            "Ctrl-C. Any other file, such as an HTML report, is served as it is "
            "beside its relative files, with its scripts blocked."
        ),
    )
    _ = open_command.add_argument(
        "document",
        metavar="FILE",
        type=Path,
        help="file to open, usually Markdown",
    )
    return parser


def completion_parser() -> argparse.ArgumentParser:
    """Return the parser margin parses with, with completion sources.

    argparse-completions calls this at build time; margin never imports
    argparse_completions when it runs.
    """
    from argparse_completions import Files, argument, complete_with

    parser = create_parser()
    complete_with(argument(parser, "open", "document"), Files())
    return parser


def main() -> int:
    """Run the margin subcommand named on the command line."""
    parser = create_parser()
    namespace = parser.parse_args()
    args = Args(document=cast(Path, namespace.document))

    if not args.document.is_file():
        parser.error(f"{args.document} is not a file")

    mermaid_script = os.environ.get(_MERMAID_SCRIPT_ENV)
    if mermaid_script is None or mermaid_script == "":
        print(f"margin: {_MERMAID_SCRIPT_ENV} is not set", file=sys.stderr)
        return 1

    try:
        serve(
            served_root(args.document),
            args.document,
            mermaid_script=Path(mermaid_script),
            on_ready=_announce_and_open,
        )
    except KeyboardInterrupt:
        pass
    return 0


def served_root(document: Path) -> Path:
    """Return the directory margin serves for DOCUMENT.

    That is the nearest enclosing jj or Git working copy, so links to files
    elsewhere in the repository work, or the document's own directory when it
    is in none.
    """
    directory = document.resolve().parent
    for candidate in (directory, *directory.parents):
        if (candidate / ".jj").is_dir() or (candidate / ".git").exists():
            return candidate
    return directory


def _announce_and_open(url: str) -> None:
    # The URL goes to stdout alone, so a caller can read it.
    print(url, flush=True)
    print("margin: serving until Ctrl-C", file=sys.stderr, flush=True)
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
