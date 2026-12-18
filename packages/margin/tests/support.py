"""Starting the margin on PATH and talking to it over HTTP, for the tests."""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
import urllib.error
import urllib.request
from pathlib import Path
from typing import Literal, cast
from urllib.parse import urlsplit, urlunsplit


class Margin:
    """A disposable server shared only by commands in this test."""

    def __init__(self, environment: dict[str, str] | None = None) -> None:
        self._state = tempfile.TemporaryDirectory()
        self.env = {
            **os.environ,
            "BROWSER": "true",
            "XDG_STATE_HOME": self._state.name,
            **({} if environment is None else environment),
        }

    def run(
        self,
        *args: str,
        cwd: Path | None = None,
        tmpdir: str | None = None,
        check: bool = True,
    ) -> subprocess.CompletedProcess[str]:
        """Run one short-lived CLI command in the isolated state directory."""
        return subprocess.run(
            ["margin", *args],
            env=self.env if tmpdir is None else {**self.env, "TMPDIR": tmpdir},
            capture_output=True,
            cwd=cwd,
            text=True,
            check=check,
            timeout=12,
        )

    def stop(self) -> None:
        """Stop the isolated instance before removing its state."""
        _ = self.run("stop", "--force")
        self._state.cleanup()


def start_margin(
    document: Path,
    environment: dict[str, str] | None = None,
    *,
    command: Literal["serve", "open"] = "serve",
) -> tuple[Margin, str]:
    """Register a fixture, wait for CLI exit and return its server and URL."""
    margin = Margin(environment)
    try:
        result = margin.run(command, str(document), check=False)
        if result.returncode != 0:
            raise RuntimeError(result.stderr)
        return margin, result.stdout.strip()
    except BaseException:
        margin.stop()
        raise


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
