"""The argparse-completions command: write a program's fish and zsh scripts."""

from __future__ import annotations

import argparse
import importlib
import importlib.util
import sys
import tempfile
from collections.abc import Callable, Sequence
from pathlib import Path

from argparse_completions.generate import CompletionError, generate_scripts

# The name a FILE.py program is imported under: anything but __main__, so its
# `if __name__ == "__main__"` block does not run.
_FILE_MODULE_NAME = "_argparse_completions_program"


def main(argv: Sequence[str] | None = None) -> int:
    """Run the command line; return its exit status.

    On any failure it prints ``argparse-completions: CAUSE`` to stderr, exits
    1, and writes no files.
    """
    arguments = _parser().parse_args(argv)
    try:
        sys.path[:0] = [str(Path(path).resolve()) for path in arguments.path]
        build_parser = _load(arguments.ref)
        program_parser = build_parser()
        if not isinstance(program_parser, argparse.ArgumentParser):
            raise CompletionError(
                f"{arguments.ref} returned {type(program_parser).__name__},"
                " not an argparse.ArgumentParser"
            )
        scripts = generate_scripts(program_parser, arguments.name)
        _write_together(
            Path(arguments.out),
            {
                f"{arguments.name}.fish": scripts.fish,
                f"_{arguments.name}": scripts.zsh,
            },
        )
    except Exception as error:  # noqa: BLE001 - every failure is reported alike
        print(f"argparse-completions: {_describe_error(error)}", file=sys.stderr)
        return 1
    return 0


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="argparse-completions",
        description="Write fish and zsh completion scripts for an argparse program.",
    )
    _ = parser.add_argument(
        "ref",
        metavar="REF",
        help=(
            "MODULE:FUNCTION or FILE.py:FUNCTION, where FUNCTION takes no arguments"
            " and returns the program's root argparse.ArgumentParser"
        ),
    )
    _ = parser.add_argument(
        "--name",
        required=True,
        help="the command the scripts complete, such as worktrees",
    )
    _ = parser.add_argument(
        "--out",
        required=True,
        metavar="DIR",
        help="folder to write NAME.fish and _NAME into, created if missing",
    )
    _ = parser.add_argument(
        "--path",
        action="append",
        default=[],
        metavar="DIR",
        help="folder put first on the import path; repeatable",
    )
    return parser


def _load(ref: str) -> Callable[[], object]:
    """Return the function REF names, importing its module or file."""
    location, separator, function_name = ref.rpartition(":")
    if separator == "" or location == "" or function_name == "":
        raise CompletionError(f"{ref!r} is not MODULE:FUNCTION or FILE.py:FUNCTION")

    if location.endswith(".py"):
        module = _import_file(Path(location))
    else:
        module = importlib.import_module(location)

    function = getattr(module, function_name, None)
    if not callable(function):
        raise CompletionError(f"{location} has no function {function_name}")
    return function


def _import_file(path: Path) -> object:
    """Import the Python file PATH as a module registered in sys.modules.

    Registration lets dataclasses and postponed annotations in it resolve
    their own module.
    """
    spec = importlib.util.spec_from_file_location(_FILE_MODULE_NAME, path)
    if spec is None or spec.loader is None:
        raise CompletionError(f"cannot import {path}")
    module = importlib.util.module_from_spec(spec)
    sys.modules[_FILE_MODULE_NAME] = module
    spec.loader.exec_module(module)
    return module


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
