"""The argparse-completions command: write a project's fish and zsh scripts.

It reads the commands a project declares in its ``pyproject.toml`` under
``[project.scripts]`` and, for each, calls the ``completion_parser()`` of the
module its entry point names.
"""

from __future__ import annotations

import argparse
import importlib
import re
import sys
import tempfile
import tomllib
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import cast

from argparse_completions.generate import CompletionError, generate_scripts

# The function each script's module exposes for this command.
PARSER_FUNCTION = "completion_parser"

# An entry point's object reference, `module:attribute`, with the optional
# extras packaging still accepts after it.
_ENTRY_POINT = re.compile(r"\s*(?P<module>[\w.]+)\s*:\s*[\w.]+\s*(\[[^\]]*\])?\s*")


def main(argv: Sequence[str] | None = None) -> int:
    """Run the command line; return its exit status.

    On any failure it prints ``argparse-completions: CAUSE`` to stderr, exits
    1, and writes no files for any script.
    """
    arguments = _parser().parse_args(argv)
    try:
        project = Path(arguments.project)
        contents: dict[str, str] = {}
        for script in _read_scripts(project):
            try:
                parser = _load_parser(project, script)
                scripts = generate_scripts(parser, script.name)
            except Exception as error:
                raise CompletionError(
                    f"script {script.name}: {_describe_error(error)}"
                ) from error
            contents[f"{script.name}.fish"] = scripts.fish
            contents[f"_{script.name}"] = scripts.zsh
        _write_together(Path(arguments.out), contents)
    except Exception as error:  # noqa: BLE001 - every failure is reported alike
        print(f"argparse-completions: {_describe_error(error)}", file=sys.stderr)
        return 1
    return 0


def completion_parser() -> argparse.ArgumentParser:
    """Return this command's parser with its completion sources."""
    from argparse_completions import Directories, argument, complete_with

    parser = _parser()
    complete_with(argument(parser, "", "project"), Directories())
    complete_with(argument(parser, "", "--out"), Directories())
    return parser


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="argparse-completions",
        description=(
            "Write fish and zsh completion scripts for each command a Python"
            " project's pyproject.toml declares under [project.scripts]."
        ),
    )
    _ = parser.add_argument(
        "project",
        nargs="?",
        default=".",
        metavar="PROJECT",
        help=(
            "folder holding pyproject.toml, with its modules under src/ or beside"
            " it; the module of each script's entry point exposes"
            f" {PARSER_FUNCTION}(), which returns the command's root"
            " argparse.ArgumentParser (default: the current folder)"
        ),
    )
    _ = parser.add_argument(
        "--out",
        required=True,
        metavar="DIR",
        help="folder to write NAME.fish and _NAME into for each script NAME,"
        " created if missing",
    )
    return parser


@dataclass(frozen=True)
class _Script:
    """A command a project declares: its name and the module it runs."""

    name: str
    module: str


def _read_scripts(project: Path) -> list[_Script]:
    """Return the scripts PROJECT's pyproject.toml declares, in its order."""
    pyproject = project / "pyproject.toml"
    try:
        with pyproject.open("rb") as file:
            metadata = tomllib.load(file)
    except FileNotFoundError:
        raise CompletionError(f"{pyproject} does not exist") from None

    declared: object = metadata.get("project", {}).get("scripts")
    if not isinstance(declared, dict) or len(declared) == 0:
        raise CompletionError(f"{pyproject} declares no [project.scripts]")

    scripts: list[_Script] = []
    # TOML table keys are always strings.
    for name, value in cast("dict[str, object]", declared).items():
        reference = _ENTRY_POINT.fullmatch(value) if isinstance(value, str) else None
        if reference is None:
            raise CompletionError(
                f"script {name}: {value!r} is not an entry point MODULE:FUNCTION"
            )
        scripts.append(_Script(name=name, module=reference["module"]))
    return scripts


def _load_parser(project: Path, script: _Script) -> argparse.ArgumentParser:
    """Import SCRIPT's module from PROJECT and return its completion parser.

    Modules import from PROJECT's src folder when it has one, else from
    PROJECT itself: the src and flat layouts setuptools discovers.
    """
    source = project / "src" if (project / "src").is_dir() else project
    if str(source.resolve()) not in sys.path:
        sys.path.insert(0, str(source.resolve()))

    try:
        module = importlib.import_module(script.module)
    except Exception as error:
        raise CompletionError(
            f"importing {script.module} failed: {_describe_error(error)}"
        ) from error

    build_parser = getattr(module, PARSER_FUNCTION, None)
    if not callable(build_parser):
        raise CompletionError(f"{script.module} has no function {PARSER_FUNCTION}")
    parser: object = build_parser()
    if not isinstance(parser, argparse.ArgumentParser):
        raise CompletionError(
            f"{script.module}.{PARSER_FUNCTION} returned"
            f" {type(parser).__name__}, not an argparse.ArgumentParser"
        )
    return parser


def _write_together(folder: Path, contents: dict[str, str]) -> None:
    """Write each of CONTENTS into FOLDER, creating it, only once all are ready.

    Each file is written beside its destination first and then renamed over
    it, so a failure leaves no partial file.
    """
    folder.mkdir(parents=True, exist_ok=True)
    staged: list[tuple[Path, Path]] = []
    try:
        for name, text in contents.items():
            with tempfile.NamedTemporaryFile(
                "w", dir=folder, prefix=f".{name}.", delete=False, encoding="utf-8"
            ) as staging:
                _ = staging.write(text)
            staged.append((Path(staging.name), folder / name))
    except BaseException:
        for staging_path, _destination in staged:
            staging_path.unlink(missing_ok=True)
        raise
    for staging_path, destination in staged:
        _ = staging_path.replace(destination)


def _describe_error(error: Exception) -> str:
    if isinstance(error, CompletionError):
        return str(error)
    return f"{type(error).__name__}: {error}"
