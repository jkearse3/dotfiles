"""Serve a document's root over local HTTP, rendering Markdown on each request."""

from __future__ import annotations

import mimetypes
import secrets
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import TYPE_CHECKING, cast, override
from urllib.parse import quote, unquote, urlsplit

from margin.render import MERMAID_SCRIPT_PATH, render_page

if TYPE_CHECKING:
    from collections.abc import Callable

# Loopback only: nothing off this machine can connect. Rex's opener forwards
# links to localhost, so the page still opens when Rex is remote.
_BIND_ADDRESS = "127.0.0.1"
_URL_HOST = "localhost"


def serve(
    root: Path,
    document: Path,
    *,
    mermaid_script: Path,
    on_ready: Callable[[str], None],
) -> None:
    """Serve ROOT until interrupted and report DOCUMENT's URL to ON_READY.

    Every file URL carries a random token as its first path segment, so other
    pages in the browser and other local users cannot guess one; only
    MERMAID_SCRIPT, served at the page's fixed Mermaid path, needs none. Files
    resolve under ROOT only, after following symbolic links. ``.md`` files
    are rendered from disk on every request; other files under ROOT are
    served as they are, sandboxed so that script in an HTML or SVG attachment
    cannot run with the page's access to the server. Blocks until
    KeyboardInterrupt, which it lets propagate after closing the socket.
    """
    with _DocumentServer(root.resolve(), mermaid_script) as server:
        port = server.server_address[1]
        relative = document.resolve().relative_to(server.root).as_posix()
        on_ready(f"http://{_URL_HOST}:{port}/{server.token}/{quote(relative)}")
        server.serve_forever()


class _DocumentServer(ThreadingHTTPServer):
    """A loopback server on a free port, holding what its handlers serve."""

    def __init__(self, root: Path, mermaid_script: Path) -> None:
        super().__init__((_BIND_ADDRESS, 0), _DocumentRequestHandler)
        self.root = root
        self.token = secrets.token_urlsafe(16)
        self.mermaid_script = mermaid_script


class _DocumentRequestHandler(BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        server = cast(_DocumentServer, self.server)
        path = unquote(urlsplit(self.path).path)

        if path == MERMAID_SCRIPT_PATH:
            self._send(
                server.mermaid_script.read_bytes(),
                "text/javascript",
                is_margin_script=True,
            )
            return

        prefix = f"/{server.token}/"
        if not path.startswith(prefix):
            self.send_error(HTTPStatus.NOT_FOUND)
            return

        target = _resolve_under(server.root, path.removeprefix(prefix))
        if target is None:
            self.send_error(HTTPStatus.NOT_FOUND)
            return

        try:
            body = target.read_bytes()
        except OSError:
            # Missing, a directory, or unreadable: all look alike to the page.
            self.send_error(HTTPStatus.NOT_FOUND)
            return

        if target.suffix == ".md":
            page = render_page(
                body.decode("utf-8", errors="replace"),
                label=target.relative_to(server.root).as_posix(),
            )
            self._send(page.encode(), "text/html; charset=utf-8", is_margin_script=True)
            return

        self._send(body, _content_type(target, body))

    def _send(
        self, body: bytes, content_type: str, *, is_margin_script: bool = False
    ) -> None:
        # IS_MARGIN_SCRIPT marks margin's own page and Mermaid bundle, the only
        # responses allowed to run script on this origin. Anything else, such
        # as an HTML attachment, is sandboxed into an opaque origin with
        # script off, so it cannot read other files or change comments.
        self.send_response(HTTPStatus.OK)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        # Reloading must show the file as it is on disk now.
        self.send_header("Cache-Control", "no-store")
        if not is_margin_script:
            self.send_header("Content-Security-Policy", "sandbox")
        self.end_headers()
        _ = self.wfile.write(body)

    @override
    def end_headers(self) -> None:
        # Every response, error pages included: a browser must not run a file
        # served as text or an image as HTML or script.
        self.send_header("X-Content-Type-Options", "nosniff")
        super().end_headers()

    @override
    def log_message(self, format: str, *args: object) -> None:
        # One line per request would bury the URL the user needs.
        pass


def _resolve_under(root: Path, relative: str) -> Path | None:
    # Resolving first follows symbolic links and "..", so neither escapes ROOT.
    try:
        target = (root / relative).resolve()
    except (OSError, ValueError):
        # ValueError: an encoded NUL byte in the path.
        return None
    if not target.is_relative_to(root):
        return None
    return target


def _content_type(file: Path, body: bytes) -> str:
    # A linked source file such as package.nix has no registered type; showing
    # it as text beats the browser downloading it.
    guessed = mimetypes.guess_type(file.name)[0]
    if guessed is not None:
        return guessed
    try:
        _ = body.decode("utf-8")
    except UnicodeDecodeError:
        return "application/octet-stream"
    return "text/plain; charset=utf-8"
