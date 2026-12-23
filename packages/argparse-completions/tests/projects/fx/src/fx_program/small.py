"""A second script in the fixture project, ``fx-small``."""

from __future__ import annotations

import argparse


def completion_parser() -> argparse.ArgumentParser:
    """The script's parser."""
    parser = argparse.ArgumentParser(prog="fx-small")
    _ = parser.add_argument("--verbose", action="store_true", help="say more")
    _ = parser.add_argument(
        "words", nargs="*", choices=["left", "right"], help="words to say"
    )
    return parser


def main() -> None:
    """Parse the command line, as the script's entry point."""
    _ = completion_parser().parse_args()
