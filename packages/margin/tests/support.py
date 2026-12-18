"""Starting the margin on PATH and talking to it over HTTP, for the tests."""

from __future__ import annotations

import json
import os
import subprocess
import urllib.error
import urllib.request
from typing import TYPE_CHECKING, Literal, cast
from urllib.parse import urlsplit, urlunsplit

if TYPE_CHECKING:
    from pathlib import Path


def start_margin(
    document: Path,
    environment: dict[str, str] | None = None,
    *,
    command: Literal["serve", "open"] = "serve",
) -> tuple[subprocess.Popen[str], str]:
    """Start margin on DOCUMENT and return the process and the URL it printed.

    $BROWSER is a command that opens nothing; ENVIRONMENT adds to or overrides
    the rest of the test's environment. The caller stops the process with
    stop_margin.
    """
    process = subprocess.Popen(
        ["margin", command, str(document)],
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        text=True,
        env={
            **os.environ,
            "BROWSER": "true",
            **({} if environment is None else environment),
        },
    )
    assert process.stdout is not None
    url = process.stdout.readline().strip()
    if url == "":
        stop_margin(process)
        raise RuntimeError("margin printed no URL")
    return process, url


def stop_margin(process: subprocess.Popen[str]) -> None:
    """Stop a margin start_margin started and release its pipe."""
    process.terminate()
    _ = process.wait()
    if process.stdout is not None:
        process.stdout.close()


def fetch(url: str) -> tuple[int, str, bytes]:
    """Return the status, content type, and body of a GET of URL."""
    return _exchange(urllib.request.Request(url))


def post_json(url: str, content: object) -> tuple[int, object]:
    """POST CONTENT as JSON to URL and return the status and the JSON answer."""
    request = urllib.request.Request(
        url,
        data=json.dumps(content).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    status, _, body = _exchange(request)
    return status, cast(object, json.loads(body))


def sibling(url: str, path: str, query: str = "") -> str:
    """Return URL with its path replaced by PATH and its query by QUERY."""
    parts = urlsplit(url)
    return urlunsplit((parts.scheme, parts.netloc, path, query, ""))


def _exchange(request: urllib.request.Request) -> tuple[int, str, bytes]:
    try:
        with urllib.request.urlopen(request) as response:
            return response.status, response.headers["Content-Type"], response.read()
    except urllib.error.HTTPError as error:
        with error:
            return error.code, error.headers.get("Content-Type", ""), error.read()
