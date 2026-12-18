"""Lifecycle checks use one isolated state directory per test."""

from __future__ import annotations

import json
import os
import re
import signal
import socket
import tempfile
import time
import unittest
from concurrent.futures import ThreadPoolExecutor
from http.client import HTTPConnection
from pathlib import Path
from typing import final, override
from urllib.parse import urlsplit

from .support import Margin, fetch
from .test_comments import COMMENT


@final
class ServiceTests(unittest.TestCase):
    margin: Margin
    root: Path
    document: Path

    @override
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.document = self.root / "verification.md"
        _ = self.document.write_text("# Test\n\nThis is the plan.\n")
        self.margin = Margin()
        self.addCleanup(self.margin.stop)

    def test_concurrent_clients_share_one_server_and_keep_separate_roots(self) -> None:
        def submit(topic: str) -> str:
            folder = self.root / topic
            folder.mkdir()
            _ = (folder / "verification.md").write_text("# Test\n\n![proof](proof.svg)")
            _ = (folder / "proof.svg").write_text(topic)
            with tempfile.TemporaryDirectory() as scratch:
                result = self.margin.run(
                    "serve", "verification.md", cwd=folder, tmpdir=scratch
                )
                return result.stdout.strip()

        with ThreadPoolExecutor(2) as pool:
            first, second = pool.map(submit, ("one", "two"))
        self.assertEqual(urlsplit(first).netloc, urlsplit(second).netloc)
        self.assertNotEqual(first, second)
        abbreviated = self.margin.run("stop", "--for", check=False)
        self.assertNotEqual(abbreviated.returncode, 0)
        refusal = self.margin.run("stop", check=False)
        self.assertNotEqual(refusal.returncode, 0)
        self.assertIn("2 documents", refusal.stderr)
        self.assertIn("margin stop --force", refusal.stderr)
        for url, topic in ((first, b"one"), (second, b"two")):
            self.assertEqual(fetch(url)[0], 200)
            root = url.rsplit("/", 1)[0]
            self.assertEqual(fetch(root + "/proof.svg")[2], topic)
            self.assertEqual(fetch(root + "/../verification.md")[0], 404)

    def test_aliases_reuse_the_live_path(self) -> None:
        alias = self.root / "alias"
        alias.symlink_to(self.document)
        first = self.margin.run("serve", str(alias)).stdout
        for path in (self.document.name, str(self.document)):
            self.assertEqual(
                self.margin.run("serve", path, cwd=self.root).stdout, first
            )
        self.assertIn("1 registered", self.margin.run("status").stdout)
        _ = self.document.write_text("# Changed\n")
        self.assertIn(b"<title>Changed</title>", fetch(first.strip())[2])

    def test_force_stop_drains_a_comment_request(self) -> None:
        url = urlsplit(self.margin.run("serve", str(self.document)).stdout.strip())
        body = json.dumps({"action": "add", "comment": COMMENT}).encode()
        client = HTTPConnection(url.netloc, timeout=6)
        self.addCleanup(client.close)
        client.putrequest("POST", url.path + "?margin=comments")
        client.putheader("Content-Length", str(len(body)))
        client.endheaders(body[:-1])
        # Leave the last byte outstanding until shutdown stops accepting HTTP.
        assert url.port is not None
        with ThreadPoolExecutor(1) as pool:
            stopped = pool.submit(self.margin.run, "stop", "--force")
            deadline = time.monotonic() + 2.5
            while time.monotonic() < deadline:
                with socket.socket() as probe:
                    if probe.connect_ex(("127.0.0.1", url.port)) != 0:
                        break
                time.sleep(0.02)
            self.assertFalse(stopped.done())
            client.send(body[-1:])
            self.assertEqual(client.getresponse().status, 200)
            self.assertEqual(stopped.result().returncode, 0)
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")
        self.assertIn(
            "Say which plan.", self.margin.run("prompt", str(self.document)).stdout
        )
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")

    def test_stalled_owner_then_crash_and_recovery(self) -> None:
        first = self.margin.run("serve", str(self.document)).stdout
        status = self.margin.run("status").stdout
        match = re.search(r"PID (\d+)", status)
        assert match is not None
        # Only the isolated server started above can own this private socket.
        pid = int(match[1])
        os.kill(pid, signal.SIGSTOP)
        try:
            result = self.margin.run("serve", str(self.document), check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")
            self.assertIn("timed out", result.stderr)
        finally:
            os.kill(pid, signal.SIGKILL)
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")
        new = self.margin.run("serve", str(self.document)).stdout
        self.assertNotEqual(first, new)
        self.assertEqual(fetch(new.strip())[0], 200)
