"""Turn an argparse parser with declared sources into fish and zsh scripts.

shtab writes the scripts. This module prepares the parser for it and renders
the completers shtab cannot express safely: choices, ``Values``, and ``Lines``
become small per-shell functions, because shtab writes choices into the
scripts unescaped and its own command completer splits zsh output on
whitespace.
"""

from __future__ import annotations

import argparse
import hashlib
import re
from collections.abc import Iterator, Mapping, Sequence
from dataclasses import dataclass

import shtab

from argparse_completions import Directories, Files, Lines, Source, Values, sources_of

__all__ = ["CompletionError", "Scripts", "generate_scripts"]


class CompletionError(Exception):
    """A program's parser or reference cannot be turned into scripts."""


@dataclass(frozen=True)
class Scripts:
    """The fish and zsh completion scripts of one program."""

    fish: str
    zsh: str


def generate_scripts(parser: argparse.ArgumentParser, name: str) -> Scripts:
    """Return the fish and zsh scripts completing PARSER as the command NAME.

    PARSER is changed in place: its ``prog`` becomes NAME, subcommand
    descriptions are rearranged, and actions gain shtab's ``complete``
    attribute, so callers pass a parser built only for completion.

    Raises CompletionError when an option string takes a value in one command
    and is a flag in another, since shtab's fish script keeps one program-wide
    list of options that take a value and would miscount positionals.
    """
    parser.prog = name
    _check_option_values(parser)

    program = re.sub(r"\W", "_", name)
    for command_parser in _command_parsers(parser):
        _describe_subcommands(command_parser)
        for action in command_parser._actions:
            _attach_completer(command_parser, action, program)

    return Scripts(
        fish=shtab.complete(parser, "fish") + _fish_offer_function(program),
        zsh=_zsh_accept_attached_values(
            _zsh_repeat_positionals(shtab.complete(parser, "zsh")), parser
        ),
    )


def _zsh_repeat_positionals(script: str) -> str:
    """Let SCRIPT's zsh specs for ``+`` and ``*`` positionals match every word.

    shtab writes them as ``(*):…`` and ``(*)::…``, which _arguments matches
    only once; ``*:…`` matches all remaining words. The variable by which the
    script recognizes that a command has such a spec changes with them.
    """
    script = re.sub(r'^  "\(\*\)::?', '  "*:', script, flags=re.MULTILINE)
    return script.replace("one_or_more='(*)'", "one_or_more='*:'")


def _zsh_accept_attached_values(script: str, parser: argparse.ArgumentParser) -> str:
    """Let SCRIPT's zsh option specs accept ``--option=value`` as well.

    shtab writes a long option that takes a value as ``--option[help]:…``,
    which _arguments matches only when the value is the next word; the spec
    ``--option=[help]:…`` accepts both forms.
    """
    long_options = {
        option
        for command_parser in _command_parsers(parser)
        for action in command_parser._get_optional_actions()
        if action.help != argparse.SUPPRESS and _takes_value(action)
        for option in action.option_strings
        if option.startswith("--")
    }
    if len(long_options) == 0:
        return script

    names = "|".join(
        re.escape(option) for option in sorted(long_options, key=len, reverse=True)
    )
    # Option names in a spec follow a quote, a repetition `*`, a brace, or a
    # comma, and precede the help bracket or the next name in a brace list.
    spec_name = re.compile(rf'(?<=["*{{,])({names})(?=\[|[,}}])')
    return "".join(
        spec_name.sub(r"\1=", line) if line.startswith('  "') else line
        for line in script.splitlines(keepends=True)
    )


def _command_parsers(
    parser: argparse.ArgumentParser,
) -> Iterator[argparse.ArgumentParser]:
    """Yield PARSER and each subcommand parser under it, each once, in order."""
    seen: set[int] = set()
    pending = [parser]
    while len(pending) > 0:
        current = pending.pop(0)
        if id(current) in seen:
            continue
        seen.add(id(current))
        yield current
        for action in current._actions:
            if isinstance(action, argparse._SubParsersAction):
                subparsers: Mapping[str, argparse.ArgumentParser] = action.choices
                pending.extend(subparsers.values())


def _check_option_values(parser: argparse.ArgumentParser) -> None:
    takes_value: dict[str, tuple[bool, str]] = {}
    for command, command_parser in _commands(parser, ""):
        for action in command_parser._get_optional_actions():
            if action.help == argparse.SUPPRESS:
                continue
            value = _takes_value(action)
            for option in action.option_strings:
                earlier = takes_value.setdefault(option, (value, command))
                if earlier[0] != value:
                    with_value, flag = (
                        (command, earlier[1]) if value else (earlier[1], command)
                    )
                    raise CompletionError(
                        f"option {option} takes a value in {_command_label(with_value)}"
                        f" but is a flag in {_command_label(flag)}"
                    )


def _commands(
    parser: argparse.ArgumentParser, command: str
) -> Iterator[tuple[str, argparse.ArgumentParser]]:
    """Yield each command path under PARSER, starting with COMMAND, and its parser."""
    yield command, parser
    for action in parser._actions:
        if isinstance(action, argparse._SubParsersAction):
            subparsers: Mapping[str, argparse.ArgumentParser] = action.choices
            for word, subparser in subparsers.items():
                yield from _commands(subparser, f"{command} {word}".strip())


def _takes_value(action: argparse.Action) -> bool:
    """Whether ACTION consumes a following word, as shtab's fish script decides."""
    return not (isinstance(action, shtab.FLAG_OPTION) or action.nargs == 0)


def _command_label(command: str) -> str:
    return f"command {command!r}" if command != "" else "the root command"


def _describe_subcommands(parser: argparse.ArgumentParser) -> None:
    """Describe each subcommand of PARSER by its help, else its description.

    shtab describes a subcommand by its parser's description first, and
    neither describes nor completes one added without help, so each public
    subcommand gets a help and its parser's description is cleared.
    """
    for action in parser._actions:
        if not isinstance(action, argparse._SubParsersAction):
            continue
        subparsers: Mapping[str, argparse.ArgumentParser] = action.choices
        helps = {pseudo.dest: pseudo.help for pseudo in action._choices_actions}
        described: set[int] = set()
        choices_actions: list[argparse.Action] = []
        for word, subparser in subparsers.items():
            if id(subparser) in described:
                continue  # an alias of a subcommand already listed
            described.add(id(subparser))
            help_text = helps.get(word)
            if help_text == argparse.SUPPRESS:
                continue
            text = (
                help_text
                if help_text is not None and help_text != ""
                else subparser.description
            )
            choices_actions.append(
                action._ChoicesPseudoAction(
                    word, (), _one_line("" if text is None else text)
                )
            )
            subparser.description = None
        action._choices_actions = choices_actions


def _attach_completer(
    parser: argparse.ArgumentParser, action: argparse.Action, program: str
) -> None:
    """Give ACTION shtab's ``complete`` from its sources and choices, if any."""
    if (
        isinstance(action, argparse._SubParsersAction)
        or action.help == argparse.SUPPRESS
    ):
        return
    if len(action.option_strings) > 0 and not _takes_value(action):
        return

    help_text = _help(parser, action)
    sources: list[Source] = []
    if action.choices is not None:
        sources.append(Values({str(choice): help_text for choice in action.choices}))
    declared = sources_of(action)
    if declared is not None:
        sources.extend(declared)
    if len(sources) == 0:
        return

    fish_body = _fish_completer(sources, help_text, action.option_strings, program)
    zsh_body = _zsh_completer(sources, help_text, _label(action), program)
    digest = hashlib.sha256((fish_body + zsh_body).encode()).hexdigest()[:12]
    function = f"_argparse_completions_{program}_{digest}"
    action.complete = {  # pyrefly: ignore[missing-attribute]
        "fish": f"({function})",
        "zsh": function,
        "preamble": {
            "fish": f"function {function}\n{fish_body}end\n",
            "zsh": f"{function}() {{\n{zsh_body}}}\n",
        },
    }


def _help(parser: argparse.ArgumentParser, action: argparse.Action) -> str:
    """ACTION's help as ``--help`` prints it, on one line; "" when it has none."""
    if action.help is None or action.help == argparse.SUPPRESS:
        return ""
    return _one_line(parser._get_formatter()._expand_help(action))


def _one_line(text: str) -> str:
    return " ".join(text.split())


def _label(action: argparse.Action) -> str:
    return action.metavar if isinstance(action.metavar, str) else action.dest


def _fish_completer(
    sources: list[Source], help_text: str, option_strings: Sequence[str], program: str
) -> str:
    """The body of a fish function printing VALUE<TAB>DESCRIPTION lines.

    OPTION_STRINGS are those of the option the function completes the value
    of, none for a positional.
    """
    offer = f"_argparse_completions_{program}_offer"
    lines = [
        f"    set -l current {_fish_current_word(option_strings)}",
        f"    set -g {offer}_seen",
    ]
    for source in sources:
        match source:
            case Values(candidates=candidates):
                for value, description in candidates.items():
                    lines.append(
                        f"    {offer} {_fish_quote(value)} {_fish_quote(description)}"
                    )
            case Lines(argv=argv, first_word=first_word):
                command = " ".join(_fish_quote(word) for word in argv)
                value = (
                    "(string match -r -- '^\\S*' (string trim -l -- $parts[1]))"
                    if first_word
                    else "$parts[1]"
                )
                # fish reports a missing command itself, past 2>/dev/null.
                lines += [
                    (
                        "    if not string match -q -- '-*' $current;"
                        f" and command -q -- {_fish_quote(argv[0])}"
                    ),
                    f"        set -l output (command {command} 2>/dev/null)",
                    "        and for line in $output",
                    "            set -l parts (string split -m1 \\t -- $line)",
                    f"            set -q parts[2]; or set parts[2] {_fish_quote(help_text)}",
                    f"            {offer} {value} $parts[2]",
                    "        end",
                    "    end",
                ]
            case Directories():
                lines.append("    __fish_complete_directories $current")
            case Files():
                lines.append("    __fish_complete_path $current")
    return "".join(f"{line}\n" for line in lines)


def _fish_current_word(option_strings: Sequence[str]) -> str:
    """A fish expression for the value being completed.

    fish gives the completer of a value attached as ``--option=value`` the
    whole word and puts each candidate after ``--option=`` itself, so the
    prefix is dropped for the long options among OPTION_STRINGS. A positional
    keeps the whole word, so a word starting with ``-`` still runs no Lines.
    """
    long_options = [option for option in option_strings if option.startswith("--")]
    if len(long_options) == 0:
        return "(commandline -ct)"
    names = "|".join(re.escape(option) for option in long_options)
    return (
        f"(string replace -r -- {_fish_quote(f'^(?:{names})=')} '' (commandline -ct))"
    )


def _fish_offer_function(program: str) -> str:
    """The fish function every completer prints its candidates through."""
    offer = f"_argparse_completions_{program}_offer"
    return (
        f"\nfunction {offer} --argument-names value description\n"
        '    test -n "$value"; or return\n'
        f"    contains -- $value ${offer}_seen; and return\n"
        f"    set -ga {offer}_seen $value\n"
        "    printf '%s\\t%s\\n' $value $description\n"
        "end\n"
    )


def _fish_quote(text: str) -> str:
    return "'" + text.replace("\\", "\\\\").replace("'", "\\'") + "'"


def _zsh_completer(
    sources: list[Source], help_text: str, label: str, program: str
) -> str:
    """The body of a zsh completion function for an ``_arguments`` action."""
    lines = [
        "  local -a described",
        "  local -A seen",
        "  local value description line output",
        "  local -i ret=1",
    ]
    offer = (
        "[[ -n $value ]] && (( ! ${+seen[$value]} )) &&"
        ' { seen[$value]=1; described+=("${value//:/\\\\:}:$description"); }'
    )
    file_completion: list[str] = []
    for source in sources:
        match source:
            case Values(candidates=candidates):
                for value, description in candidates.items():
                    lines.append(
                        f"  value={_zsh_quote(value)} description={_zsh_quote(description)}"
                    )
                    lines.append(f"  {offer}")
            case Lines(argv=argv, first_word=first_word):
                command = " ".join(_zsh_quote(word) for word in argv)
                lines += [
                    (
                        "  if [[ $PREFIX != -* ]] &&"
                        f" output=$(command {command} 2>/dev/null); then"
                    ),
                    '    for line in "${(@f)output}"; do',
                    "      value=${line%%$'\\t'*}",
                    "      if [[ $line == *$'\\t'* ]]; then",
                    "        description=${line#*$'\\t'}",
                    "      else",
                    f"        description={_zsh_quote(help_text)}",
                    "      fi",
                ]
                if first_word:
                    lines.append("      value=${${value##[[:space:]]#}%%[[:space:]]*}")
                lines += [f"      {offer}", "    done", "  fi"]
            case Directories():
                # Not _files -/ or _directories: they offer every file when no
                # folder matches.
                file_completion += [
                    "  local -a expl",
                    "  _wanted directories expl directory _path_files -/ && ret=0",
                ]
            case Files():
                file_completion.append("  _files && ret=0")
    lines.append(
        f"  (( $#described )) && _describe -t values {_zsh_quote(label)} described"
        " && ret=0"
    )
    lines += file_completion
    lines.append("  return ret")
    return "".join(f"{line}\n" for line in lines)


def _zsh_quote(text: str) -> str:
    return "'" + text.replace("'", "'\\''") + "'"
