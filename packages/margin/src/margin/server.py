"""Serve a document's root over local HTTP, rendering Markdown on each request."""

from __future__ import annotations

import json
import mimetypes
import secrets
from dataclasses import asdict
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import TYPE_CHECKING, cast, override
from urllib.parse import quote, unquote, urlsplit

from margin.comments import (
    Comment,
    CommentError,
    CommentStore,
    parse_comment_draft,
    parse_comment_status,
)
from margin.prompt import compose_prompt
from margin.render import MERMAID_SCRIPT_PATH, render_page

if TYPE_CHECKING:
    from collections.abc import Callable

# Loopback only: nothing off this machine can connect. Rex's opener forwards
# links to localhost, so the page still opens when Rex is remote.
_BIND_ADDRESS = "127.0.0.1"
_URL_HOST = "localhost"

# A Markdown URL with this query reads or changes the document's comments.
_COMMENTS_QUERY = "margin=comments"
# A Markdown URL with this query answers with `margin prompt`'s message.
_PROMPT_QUERY = "margin=prompt"
# Far above any comment a person types; bounds what one request can make the
# server read.
_MAX_REQUEST_BYTES = 1_000_000


def serve(
    root: Path,
    document: Path,
    *,
    mermaid_script: Path,
    comments: CommentStore,
    on_ready: Callable[[str], None],
) -> None:
    """Serve ROOT until interrupted and report DOCUMENT's URL to ON_READY.

    Every file URL carries a random token as its first path segment, so other
    pages in the browser and other local users cannot guess one; only
    MERMAID_SCRIPT, served at the page's fixed Mermaid path, needs none. Files
    resolve under ROOT only, after following symbolic links. ``.md`` files
    are rendered from disk on every request; other files under ROOT are
    served as they are, sandboxed so that script in an HTML or SVG attachment
    cannot run with the page's access to the server.

    A Markdown file's URL with the query ``margin=comments`` answers GET with
    the file's comments from COMMENTS as ``{"comments": [...]}``, and POST of
    ``{"action": "add", "comment": {...}}``,
    ``{"action": "set-status", "id": ..., "status": ...}``, or
    ``{"action": "delete", "id": ...}`` by making that change and answering
    with the comments as they then are. A request margin cannot carry out is
    answered 400 with ``{"error": message}``. The query ``margin=prompt``
    answers GET with the message ``margin prompt`` prints, as plain text.

    Blocks until KeyboardInterrupt, which it lets propagate after closing the
    socket.
    """
    with _DocumentServer(root.resolve(), mermaid_script, comments) as server:
        port = server.server_address[1]
        relative = document.resolve().relative_to(server.root).as_posix()
        on_ready(f"http://{_URL_HOST}:{port}/{server.token}/{quote(relative)}")
        server.serve_forever()


class _DocumentServer(ThreadingHTTPServer):
    """A loopback server on a free port, holding what its handlers serve."""

    def __init__(
        self, root: Path, mermaid_script: Path, comments: CommentStore
    ) -> None:
        super().__init__((_BIND_ADDRESS, 0), _DocumentRequestHandler)
        self.root = root
        self.token = secrets.token_urlsafe(16)
        self.mermaid_script = mermaid_script
        self.comments = comments


class _DocumentRequestHandler(BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        server = cast(_DocumentServer, self.server)
        url = urlsplit(self.path)

        if unquote(url.path) == MERMAID_SCRIPT_PATH:
            self._send(
                server.mermaid_script.read_bytes(),
                "text/javascript",
                is_margin_script=True,
            )
            return

        target = self._target(server)
        if target is None:
            self.send_error(HTTPStatus.NOT_FOUND)
            return

        if url.query == _COMMENTS_QUERY and target.suffix == ".md":
            self._answer_comments(lambda: server.comments.comments(target))
            return

        if url.query == _PROMPT_QUERY and target.suffix == ".md":
            self._answer_prompt(server.comments, target)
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

    def do_POST(self) -> None:
        server = cast(_DocumentServer, self.server)
        target = self._target(server)
        if (
            target is None
            or target.suffix != ".md"
            or not target.is_file()
            or urlsplit(self.path).query != _COMMENTS_QUERY
        ):
            self.send_error(HTTPStatus.NOT_FOUND)
            return

        self._answer_comments(
            lambda: _change_comments(server.comments, target, self._json_body())
        )

    def _target(self, server: _DocumentServer) -> Path | None:
        # The file a tokened URL names under the served root, or None.
        path = unquote(urlsplit(self.path).path)
        prefix = f"/{server.token}/"
        if not path.startswith(prefix):
            return None
        return _resolve_under(server.root, path.removeprefix(prefix))

    def _json_body(self) -> object:
        try:
            length = int(self.headers.get("Content-Length", "0"))
        except ValueError as error:
            raise CommentError("Content-Length is not a number") from error
        if length < 0 or length > _MAX_REQUEST_BYTES:
            raise CommentError("request is too large")
        try:
            return cast(object, json.loads(self.rfile.read(length)))
        except json.JSONDecodeError as error:
            raise CommentError(f"request is not JSON: {error}") from error

    def _answer_comments(self, change: Callable[[], list[Comment]]) -> None:
        try:
            comments = change()
        except CommentError as error:
            self._send_json({"error": str(error)}, HTTPStatus.BAD_REQUEST)
            return
        except OSError as error:
            message = f"cannot save comments: {error}"
            self._send_json({"error": message}, HTTPStatus.INTERNAL_SERVER_ERROR)
            return
        self._send_json({"comments": [asdict(comment) for comment in comments]})

    def _answer_prompt(self, store: CommentStore, document: Path) -> None:
        try:
            message = compose_prompt(document, store.comments(document))
        except (CommentError, OSError) as error:
            self._send_json({"error": str(error)}, HTTPStatus.BAD_REQUEST)
            return
        self._send(message.encode(), "text/plain; charset=utf-8")

    def _send_json(self, content: object, status: HTTPStatus = HTTPStatus.OK) -> None:
        self._send(json.dumps(content).encode(), "application/json", status)

    def _send(
        self,
        body: bytes,
        content_type: str,
        status: HTTPStatus = HTTPStatus.OK,
        *,
        is_margin_script: bool = False,
    ) -> None:
        # IS_MARGIN_SCRIPT marks margin's own page and Mermaid bundle, the only
        # responses allowed to run script on this origin. Anything else, such
        # as an HTML attachment, is sandboxed into an opaque origin with
        # script off, so it cannot read other files or change comments.
        self.send_response(status)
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


def _change_comments(
    store: CommentStore, document: Path, request: object
) -> list[Comment]:
    # Carries out one POSTed change and returns the comments it leaves.
    if not isinstance(request, dict):
        raise CommentError("request is not a JSON object")
    fields = cast(dict[str, object], request)
    action = fields.get("action")
    if action == "add":
        _ = store.add(document, parse_comment_draft(fields.get("comment")))
    elif action == "set-status":
        status = parse_comment_status(fields.get("status"))
        _ = store.set_status(document, _comment_id(fields), status)
    elif action == "delete":
        store.delete(document, _comment_id(fields))
    else:
        raise CommentError(f"unknown action {action!r}")
    return store.comments(document)


def _comment_id(fields: dict[str, object]) -> str:
    comment_id = fields.get("id")
    if not isinstance(comment_id, str):
        raise CommentError("id is not a string")
    return comment_id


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
