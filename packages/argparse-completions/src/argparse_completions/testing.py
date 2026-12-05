"""Complete a command line in real fish or zsh, for completion tests.

Programs' tests import this at test time only; no program imports it when it
runs. Both shells run without user configuration, with the script under test
as the only completion for its command.
"""

from __future__ import annotations

import os
import pty
import select
import shlex
import subprocess
import tempfile
import termios
import time
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Literal

__all__ = ["SHELLS", "Shell", "complete", "installed_script"]

type Shell = Literal["fish", "zsh"]

SHELLS: tuple[Shell, ...] = ("fish", "zsh")

# How long zsh may take to start or to complete before a test fails.
_ZSH_TIMEOUT_SECONDS = 20

# The rows and columns of zsh's terminal.
_ZSH_TERMINAL_SIZE = (200, 4000)


def installed_script(share: Path, shell: Shell, name: str) -> Path:
    """Return the completion script for NAME under SHARE, laid out as
    nixpkgs' ``installShellCompletion`` installs it."""
    if shell == "fish":
        return share / "fish" / "vendor_completions.d" / f"{name}.fish"
    return share / "zsh" / "site-functions" / f"_{name}"


def complete(
    shell: Shell,
    script: Path,
    commandline: str,
    *,
    cwd: Path,
    env: Mapping[str, str] | None = None,
) -> dict[str, str]:
    """Return what SHELL offers to complete COMMANDLINE's last word.

    SCRIPT is the fish script ``NAME.fish`` or the zsh script ``_NAME``. Each
    candidate maps to its description, "" when it has none. A candidate is the
    text the shell would insert for it, such as ``folder/`` for a directory.
    fish replaces the whole word, so a value attached as ``--option=`` keeps
    that prefix in fish, such as ``--option=folder/``, while zsh inserts only
    ``folder/`` after it. The shell runs in CWD with ENV, or this process's
    environment.

    Raises RuntimeError when fish writes to stderr while completing, since an
    interactive fish would print that over the command line.
    """
    environment = dict(os.environ if env is None else env)
    if shell == "fish":
        return _fish_candidates(script, commandline, cwd, environment)
    return _zsh_candidates(script, commandline, cwd, environment)


def _fish_candidates(
    script: Path, commandline: str, cwd: Path, env: dict[str, str]
) -> dict[str, str]:
    result = subprocess.run(
        [
            "fish",
            "--no-config",
            "-c",
            "set -g fish_complete_path; source $argv[1]; complete -C $argv[2]",
            str(script),
            commandline,
        ],
        cwd=cwd,
        env=env,
        check=True,
        capture_output=True,
        text=True,
    )
    if result.stderr != "":
        raise RuntimeError(
            f"fish wrote to stderr completing {commandline!r}:\n{result.stderr}"
        )

    lines = (line.partition("\t") for line in result.stdout.splitlines() if line != "")
    return {value: description for value, _, description in lines}


# Sourced by an interactive zsh: compadd is wrapped so every call that adds
# candidates is recorded with its options, matches, and display strings, as
# NUL-separated fields in records separated by \x1e. list-grouped off makes
# _describe give each candidate its own "VALUE -- DESCRIPTION" display.
_ZSH_SETUP = r"""
PS1=; PS2=
fpath=(%(fpath)s $fpath)
autoload -Uz compinit
compinit -D -u
zstyle ':completion:*' list-grouped false
function compadd {
  local -a __matches __displays
  local __display_name= __i
  for (( __i = 1; __i <= $#; __i++ )); do
    case ${@[__i]} in
      (-d) __display_name=${@[__i+1]} ;;
      (-d?*) __display_name=${@[__i]#-d} ;;
      (-|--) break ;;
    esac
  done
  if [[ -n $__display_name ]]; then
    __displays=("${(@P)__display_name}")
    builtin compadd -O __matches -D __displays "$@"
  else
    builtin compadd -O __matches "$@"
  fi
  print -rn -- "${(pj:\0:)@}"$'\x1f'"${(pj:\0:)__matches}"$'\x1f'"${(pj:\0:)__displays}"$'\x1e' >> %(capture)s
  builtin compadd "$@"
}
function _capture_completion { _main_complete; print done >| %(done)s; }
zle -C capture-completion complete-word _capture_completion
bindkey '^I' capture-completion
print ready >| %(ready)s
"""


def _zsh_candidates(
    script: Path, commandline: str, cwd: Path, env: dict[str, str]
) -> dict[str, str]:
    with tempfile.TemporaryDirectory() as temporary:
        folder = Path(temporary)
        capture = folder / "capture"
        done = folder / "done"
        ready = folder / "ready"
        setup = folder / "setup.zsh"
        _ = setup.write_text(
            _ZSH_SETUP
            % {
                "fpath": shlex.quote(str(script.parent)),
                "capture": shlex.quote(str(capture)),
                "done": shlex.quote(str(done)),
                "ready": shlex.quote(str(ready)),
            }
        )

        controller, terminal = pty.openpty()
        # Wide enough that zsh never shortens a description to fit.
        termios.tcsetwinsize(terminal, _ZSH_TERMINAL_SIZE)
        process = subprocess.Popen(
            ["zsh", "-f"],
            cwd=cwd,
            env={**env, "TERM": "dumb"},
            stdin=terminal,
            stdout=terminal,
            stderr=terminal,
            close_fds=True,
        )
        os.close(terminal)
        try:
            _ = os.write(controller, f"source {shlex.quote(str(setup))}\n".encode())
            _wait_for(ready, controller, process)
            # Typed without a newline, then Tab runs the capturing widget.
            _ = os.write(controller, commandline.encode() + b"\t")
            _wait_for(done, controller, process)
        finally:
            process.kill()
            _ = process.wait()
            os.close(controller)

        records = capture.read_bytes().decode() if capture.exists() else ""
    return dict(_zsh_added(records, cwd, env.get("HOME", "")))


def _wait_for(path: Path, controller: int, process: subprocess.Popen[bytes]) -> None:
    """Wait until zsh creates PATH, draining its terminal output meanwhile."""
    deadline = time.monotonic() + _ZSH_TIMEOUT_SECONDS
    while not path.exists():
        if time.monotonic() >= deadline:
            raise TimeoutError(f"zsh did not create {path}")
        if process.poll() is not None:
            raise RuntimeError(f"zsh exited with status {process.returncode}")
        no_descriptors: list[int] = []
        readable, _, _ = select.select(
            [controller], no_descriptors, no_descriptors, 0.05
        )
        if len(readable) > 0:
            _ = os.read(controller, 65536)


# compadd's options that take an argument, attached or as the next word.
_COMPADD_ARGUMENT_OPTIONS = frozenset("PSpsiIWdJVXxrRMFEOADo")


def _zsh_added(records: str, cwd: Path, home: str) -> Iterator[tuple[str, str]]:
    """Yield each candidate the recorded compadd calls added, with its description.

    Calls that only query matches (with -O, -A, or -D) add nothing and are
    skipped.
    """
    for record in records.split("\x1e"):
        if record == "":
            continue
        arguments, matches, displays = (
            field.split("\0") if field != "" else [] for field in record.split("\x1f")
        )
        options, flags = _compadd_options(arguments)
        if len({"O", "A", "D"} & options.keys()) > 0:
            continue
        for index, match in enumerate(matches):
            display = displays[index] if index < len(displays) else ""
            yield _inserted(match, options, flags, cwd, home), _description(display)


def _compadd_options(arguments: Sequence[str]) -> tuple[dict[str, str], set[str]]:
    """Split compadd's ARGUMENTS into options with values and bare flags."""
    options: dict[str, str] = {}
    flags: set[str] = set()
    index = 0
    while index < len(arguments):
        word = arguments[index]
        index += 1
        if word in ("-", "--") or not word.startswith("-"):
            break
        for position, letter in enumerate(word[1:], start=1):
            if letter not in _COMPADD_ARGUMENT_OPTIONS:
                flags.add(letter)
                continue
            if position + 1 < len(word):
                options[letter] = word[position + 1 :]
            elif index < len(arguments):
                options[letter] = arguments[index]
                index += 1
            break
    return options, flags


def _inserted(
    match: str, options: Mapping[str, str], flags: set[str], cwd: Path, home: str
) -> str:
    """The text zsh inserts for MATCH: prefixes, the match, its suffix, and a
    slash after a directory added as a file name.

    A file name is looked up in the folder -W names, else after its typed
    prefix, with ~ as zsh's HOME.
    """
    prefix = options.get("P", "") + options.get("p", "")
    text = prefix + match + options.get("s", "")
    if "f" in flags:
        folder = options.get("W", "")
        typed = folder + match if folder != "" else prefix + match
        if typed == "~" or typed.startswith("~/"):
            typed = home + typed[1:]
        path = Path(typed)
        if (path if path.is_absolute() else cwd / path).is_dir():
            text += "/"
    return text


def _description(display: str) -> str:
    _, separator, description = display.partition(" -- ")
    return description.strip() if separator != "" else ""
