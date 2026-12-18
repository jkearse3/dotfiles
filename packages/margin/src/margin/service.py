"""The per-user Margin process and its private, sequential CLI requests."""

from __future__ import annotations

import contextlib
import fcntl
import json
import os
import socket
import stat
import subprocess
import sys
import threading
import time
import unicodedata
from pathlib import Path
from typing import Literal

from margin.server import DocumentServer

Action = Literal[
    "serve",
    "index",
    "list",
    "close",
    "status",
    "stop",
    "force-stop",
    "open-id",
    "prompt-id",
    "close-id",
    "completions",
]
_SOCKET = Path("server.sock")
_TIMEOUT = 5
_VERSION = 1


class ServiceError(Exception):
    """An actionable error for the CLI, including refusal to stop."""


def request(action: Action, argument: str | Path = "") -> str:
    """Send one request from the CLI. Only serve and index start a missing owner.

    Use a relative socket address for short Unix socket path limits. The CLI
    resolves file arguments before entering the private runtime directory.
    """
    state = os.environ.get("XDG_STATE_HOME", "")
    if state == "":
        state = str(Path.home() / ".local/state")
    runtime = Path(state).resolve() / "margin" / "run"
    runtime.mkdir(mode=0o700, parents=True, exist_ok=True)
    info = runtime.lstat()
    if (
        not stat.S_ISDIR(info.st_mode)
        or info.st_uid != os.getuid()
        or (info.st_mode & 0o077) != 0
    ):
        raise ServiceError(f"expected a private directory owned by you: {runtime}")

    with contextlib.chdir(runtime):
        try:
            return _exchange(action, str(argument))
        except TimeoutError as error:
            raise ServiceError(
                "server timed out. Check margin status before retrying."
            ) from error
        except ConnectionError as error:
            raise ServiceError(
                "server disconnected. Check margin status before retrying."
            ) from error


def _exchange(action: Action, argument: str) -> str:
    deadline = time.monotonic() + _TIMEOUT
    with socket.socket(socket.AF_UNIX) as client:
        while True:
            if time.monotonic() >= deadline:
                raise TimeoutError
            client.settimeout(_TIMEOUT)
            try:
                client.connect(str(_SOCKET))
                break
            except (FileNotFoundError, ConnectionRefusedError):
                with Path("server.lock").open("a") as lock:
                    try:
                        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    except BlockingIOError:
                        # Another starter holds the lock but has not bound yet.
                        time.sleep(0.025)
                        continue
                    if action in ("list", "completions"):
                        return ""
                    if action in ("close", "open-id", "prompt-id", "close-id"):
                        raise ServiceError(f"not registered: {argument}")
                    if action not in ("serve", "index"):
                        return "stopped"
                    _start(lock.fileno())

        payload = json.dumps([_VERSION, action, argument])
        client.sendall(payload.encode() + b"\n")
        with client.makefile("rb") as reader:
            reply = reader.readline()
        if reply == b"":
            raise ServiceError(
                "server disconnected before replying. Check margin status."
            )
        match json.loads(reply):
            case [True, str(message)]:
                return message
            case [False, str(message)]:
                raise ServiceError(message)
            case _:
                raise ServiceError("no valid reply from the Margin server")


def _start(lock_fd: int) -> None:
    """Hand the locked descriptor and listening socket to a detached interpreter."""
    script = os.environ.get("MARGIN_MERMAID_JS")
    if script is None or script == "":
        raise ServiceError("MARGIN_MERMAID_JS is not set")
    if _SOCKET.is_socket():
        _SOCKET.unlink()
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(str(_SOCKET))
        listener.listen()
        # The packaged entry point adds its dependencies directly to sys.path.
        # Use the same installation without importing from the working directory.
        env = {
            key: os.environ[key]
            for key in ("HOME", "PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "LANG")
            if key in os.environ
        }
        env["XDG_STATE_HOME"] = str(Path.cwd().parent.parent)
        env["PYTHONPATH"] = os.pathsep.join(p for p in sys.path if os.path.isabs(p))
        _ = subprocess.Popen(
            [
                sys.executable,
                "-sP",
                "-m",
                "margin.service",
                str(listener.fileno()),
                script,
            ],
            env=env,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
            pass_fds=(lock_fd, listener.fileno()),
        )


def _run(listener: socket.socket, mermaid_script: Path) -> None:
    """Process CLI requests one at a time so registration cannot race the stop guard."""
    with DocumentServer(mermaid_script) as server:
        thread = threading.Thread(target=server.serve_forever, args=(0.05,))
        thread.start()
        try:
            while True:
                connection, _ = listener.accept()
                with connection:
                    connection.settimeout(_TIMEOUT)
                    try:
                        with connection.makefile("rb") as reader:
                            payload = reader.readline(65536)
                        message, stopping = _dispatch(server, payload)
                    except (ServiceError, ValueError, OSError) as error:
                        _reply(connection, False, str(error))
                        continue
                    if stopping:
                        listener.close()
                        server.shutdown()
                        # Join accepted HTTP requests before acknowledging shutdown.
                        server.server_close()
                        _reply(connection, True, message)
                        return
                    _reply(connection, True, message)
        finally:
            server.shutdown()
            thread.join()


def _reply(connection: socket.socket, ok: bool, message: str) -> None:
    # A CLI that exits early must not take the other registrations down with it.
    with contextlib.suppress(OSError):
        connection.sendall(json.dumps([ok, message]).encode() + b"\n")


def _dispatch(server: DocumentServer, payload: bytes) -> tuple[str, bool]:
    """Return the response and whether the server should drain and exit."""
    count = len(server.registry)
    match json.loads(payload):
        case [1, "serve", str(filename)]:
            path = Path(filename)
            if not path.is_absolute() or not path.is_file():
                raise ServiceError(f"{path} is not a file")
            return server.registry.register(path).url(server.origin), False
        case [1, "index", ""]:
            return server.origin + server.index_path, False
        case [1, "list", ""]:
            return "\n\n".join(
                f"{entry.report_id}  {_display(entry.title())}\n  {_display(str(entry.path))}\n  {entry.url(server.origin)}"
                for entry in server.registry.entries()
            ), False
        case [1, "completions", ""]:
            return "\n".join(
                f"{entry.report_id}\t{_display(entry.title())}"
                for entry in server.registry.entries()
            ), False
        case [1, "open-id" | "prompt-id" | "close-id" as action, str(report_id)]:
            entry = server.registry.by_id(report_id)
            if entry is None:
                raise ServiceError(f"not registered: {report_id}. Check margin list.")
            if action == "close-id":
                server.registry.dismiss(entry.token)
                return "", False
            if not entry.path.is_file() or entry.path.resolve() != entry.path:
                raise ServiceError(f"file unavailable: {entry.path}")
            if action == "prompt-id":
                return str(entry.path), False
            return entry.url(server.origin), False
        case [1, "close", str(filename)]:
            if not server.registry.close(Path(filename)):
                raise ServiceError(f"not registered: {filename}")
            return "", False
        case [1, "status", ""]:
            return (
                f"running (PID {os.getpid()}) {server.origin} — {count} registered",
                False,
            )
        case [1, "stop" | "force-stop" as action, ""]:
            if count > 0 and action == "stop":
                raise ServiceError(
                    f"{count} documents registered. Use margin stop --force to dismiss them and stop."
                )
            return "stopped", True
        case _:
            raise ServiceError(
                "incompatible request. Stop the running version of Margin first."
            )


def _display(value: str) -> str:
    # Titles and filenames can contain terminal escapes or forged list rows.
    return "".join(
        ascii(c)[1:-1] if unicodedata.category(c) in {"Cc", "Cs", "Zl", "Zp"} else c
        for c in value
    )


if __name__ == "__main__":
    # The inherited lock stays open until process exit, including socket cleanup.
    with socket.socket(fileno=int(sys.argv[1])) as control:
        try:
            _run(control, Path(sys.argv[2]))
        finally:
            _SOCKET.unlink(missing_ok=True)
