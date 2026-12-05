"""Declare where an argparse program's arguments get their completion candidates.

The module each ``[project.scripts]`` entry point of a program's
``pyproject.toml`` names exposes a ``completion_parser()`` function that builds
the parser its own parsing uses, then attaches sources to arguments found with
``argument``. The ``argparse-completions`` command calls that function for each
script at build time and writes fish and zsh scripts from the result. Only
``completion_parser()`` imports this module, so a program never loads it when it
runs.

An argument with no source offers its ``choices``, or nothing: no shell falls
back to file names.
"""

from __future__ import annotations

import argparse
from collections.abc import Mapping
from dataclasses import dataclass

__all__ = [
    "Directories",
    "Files",
    "Lines",
    "Source",
    "Values",
    "argument",
    "complete_with",
]


@dataclass(frozen=True)
class Values:
    """Fixed candidates, each mapped to the description shells show beside it."""

    candidates: Mapping[str, str]


@dataclass(frozen=True)
class Lines:
    """The candidates a command prints when Tab is pressed.

    The shell runs ARGV in its current directory and environment, without a
    shell in between, and offers each output line, which is ``VALUE`` or
    ``VALUE<TAB>DESCRIPTION``; a line without a description gets the
    argument's help. With FIRST_WORD, only each line's first whitespace-separated
    word is the value. A command that is missing or exits non-zero offers
    nothing, with its stderr hidden. Nothing runs while the word being completed
    starts with ``-``.
    """

    argv: tuple[str, ...]
    first_word: bool = False


@dataclass(frozen=True)
class Directories:
    """The shell's own directory completion."""


@dataclass(frozen=True)
class Files:
    """The shell's own file completion."""


type Source = Values | Lines | Directories | Files

# The attribute complete_with sets on an action; generation reads it back.
_SOURCES_ATTRIBUTE = "argparse_completions_sources"


def argument(
    parser: argparse.ArgumentParser, command: str, name: str
) -> argparse.Action:
    """Return the argument NAME of the subcommand COMMAND of PARSER.

    COMMAND is the space-separated subcommand path, "" for PARSER itself and,
    for example, "repo add" for a nested one. NAME is one of the argument's
    option strings, such as ``--base``, or a positional's ``dest``.

    Raises ValueError naming both when there is no such subcommand or argument,
    so a renamed argument fails the build instead of losing its completion.
    """
    subparser = parser
    for word in command.split():
        subparser = _subcommand(subparser, word, command)

    for action in subparser._actions:
        if name in action.option_strings:
            return action
        if len(action.option_strings) == 0 and action.dest == name:
            return action
    raise ValueError(f"command {command!r} has no argument {name!r}")


def _subcommand(
    parser: argparse.ArgumentParser, word: str, command: str
) -> argparse.ArgumentParser:
    for action in parser._actions:
        if isinstance(action, argparse._SubParsersAction):
            choices: Mapping[str, argparse.ArgumentParser] = action.choices
            if word in choices:
                return choices[word]
    raise ValueError(f"command {command!r} has no subcommand {word!r}")


def complete_with(action: argparse.Action, *sources: Source) -> None:
    """Make ACTION's candidates the union of SOURCES, each value offered once.

    Raises ValueError when ACTION already has sources or SOURCES is empty, so
    one argument's sources are declared in one place.
    """
    if len(sources) == 0:
        raise ValueError(f"no sources given for {_label(action)}")
    if sources_of(action) is not None:
        raise ValueError(f"{_label(action)} already has sources")
    setattr(action, _SOURCES_ATTRIBUTE, sources)


def sources_of(action: argparse.Action) -> tuple[Source, ...] | None:
    """Return the sources complete_with gave ACTION, or None if it gave none.

    For the generator; programs declare sources with complete_with.
    """
    sources: tuple[Source, ...] | None = getattr(action, _SOURCES_ATTRIBUTE, None)
    return sources


def _label(action: argparse.Action) -> str:
    if len(action.option_strings) > 0:
        return "/".join(action.option_strings)
    return action.dest
