"""A fixture program using every completion feature, completed as ``fx``."""

from __future__ import annotations

import argparse


def build_parser() -> argparse.ArgumentParser:
    """The fixture's parser, as its own parsing would build it."""
    parser = argparse.ArgumentParser(prog="fx", description="fixture program")
    commands = parser.add_subparsers(dest="command", required=True)

    alpha = commands.add_parser(
        "alpha", help="the alpha command", description="a longer alpha description"
    )
    _ = alpha.add_argument("target", help="target to use")
    _ = alpha.add_argument("extra", nargs="?", help="an extra word of your own")
    _ = alpha.add_argument(
        "--app",
        action="append",
        choices=["rex", "it's", "x$y"],
        help='the app\'s name: "quoted" and $dollar',
    )
    _ = alpha.add_argument(
        "--dry-run",
        action="store_true",
        help="change nothing, a description long enough that an 80-column terminal"
        " would cut it short before its end",
    )
    format_group = alpha.add_mutually_exclusive_group()
    _ = format_group.add_argument("--json", action="store_true", help="print JSON")
    _ = format_group.add_argument("--names", action="store_true", help="print names")
    _ = alpha.add_argument("--remote", help="remote to use")
    _ = alpha.add_argument("--hidden", help=argparse.SUPPRESS)

    beta = commands.add_parser("beta", description="beta has only a description")
    _ = beta.add_argument("folder", nargs="?", help="a folder: with a colon")
    _ = beta.add_argument("--json", action="store_true", help="print JSON")
    _ = beta.add_argument("--into", help="folder to write into")

    gamma = commands.add_parser("gamma", help="nested commands")
    gamma_commands = gamma.add_subparsers(dest="gamma_command", required=True)
    delta = gamma_commands.add_parser("delta", help="the delta command ünïcode")
    _ = delta.add_argument("file", help="a file")

    _ = commands.add_parser("secret", help=argparse.SUPPRESS)
    return parser


def completion_parser() -> argparse.ArgumentParser:
    """The fixture's parser with its completion sources."""
    from argparse_completions import (
        Directories,
        Files,
        Lines,
        Values,
        argument,
        complete_with,
    )

    parser = build_parser()
    complete_with(
        argument(parser, "alpha", "target"),
        Values({"fixed": "a fixed one", "shared": "from values"}),
        Lines(("fx-list",)),
    )
    complete_with(
        argument(parser, "alpha", "--remote"),
        Lines(("fx-remotes",), first_word=True),
        Lines(("fx-missing-command",)),
        Lines(("fx-failing",)),
    )
    complete_with(argument(parser, "beta", "folder"), Directories())
    complete_with(argument(parser, "beta", "--into"), Directories())
    complete_with(argument(parser, "gamma delta", "file"), Files())
    return parser


def returns_nothing() -> None:
    """Not a parser, for the failure tests."""


def missing_argument() -> argparse.ArgumentParser:
    """Names an argument the parser does not have, for the failure tests."""
    from argparse_completions import Files, argument, complete_with

    parser = build_parser()
    complete_with(argument(parser, "alpha", "--no-such-option"), Files())
    return parser


def colliding_options() -> argparse.ArgumentParser:
    """Uses --json as a flag in one command and with a value in another."""
    parser = argparse.ArgumentParser(prog="fx")
    commands = parser.add_subparsers(dest="command")
    _ = commands.add_parser("one").add_argument("--json", action="store_true")
    _ = commands.add_parser("two").add_argument("--json", metavar="FILE")
    return parser
