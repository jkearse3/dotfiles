"""Picking active documents in fzf when margin close is given none."""

from __future__ import annotations

import os
import shutil
import subprocess

from margin.service import request

# fzf's exit statuses when the user closes it without choosing: no line matched
# the query, or the user pressed Esc or ctrl-c.
_FZF_NO_MATCH = 1
_FZF_INTERRUPTED = 130
# Columns fzf keeps for its pointer, selection marker and scrollbar.
_FZF_GUTTER_COLUMNS = 4


class PickerError(Exception):
    """There is no terminal to pick in, or fzf could not be started or failed."""


def pick_documents() -> list[str] | None:
    """Ask in fzf which active documents to close and return their IDs.

    Tab marks several; Enter alone takes the line under the cursor. Returns an
    empty list when the user picks none, and None when no document is active.

    fzf is $MARGIN_FZF_PATH, else fzf on PATH. Raises PickerError when
    there is no terminal to pick in, or fzf cannot be started or fails.
    """
    columns = shutil.get_terminal_size().columns - _FZF_GUTTER_COLUMNS
    listing = request("list", str(columns))
    if listing == "":
        return None

    # Without a terminal fzf waits on /dev/console for keys nobody can type.
    try:
        os.close(os.open("/dev/tty", os.O_RDWR))
    except OSError as error:
        raise PickerError(
            f"no FILE or @ID given, and there is no terminal to pick one in: {error}"
        ) from error

    fzf_command = [
        os.environ.get("MARGIN_FZF_PATH", "fzf"),
        "--multi",
        "--header-lines=1",
        # Tab marks a line and moves down, so start at the top; fzf's default
        # layout starts at the bottom, where a second Tab would unmark it.
        "--layout=reverse",
        "--prompt=Close documents (Tab marks several)> ",
    ]
    try:
        result = subprocess.run(
            fzf_command, input=listing, stdout=subprocess.PIPE, text=True, check=False
        )
    except OSError as error:
        raise PickerError(
            f"no FILE or @ID given, and fzf could not run to pick one: {error}"
        ) from error
    if result.returncode in (_FZF_NO_MATCH, _FZF_INTERRUPTED):
        return []
    if result.returncode != 0:
        raise PickerError(
            f"no FILE or @ID given, and fzf exited with {result.returncode}"
        )

    return [line.split(maxsplit=1)[0] for line in result.stdout.splitlines()]
