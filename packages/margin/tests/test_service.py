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

from .support import Margin, fetch, post_json
from .test_comments import COMMENT, comments_url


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

    def test_manage_identical_titles_and_names_by_full_path(self) -> None:
        other = self.root / "other folder" / self.document.name
        other.parent.mkdir()
        _ = other.write_text("# Test\n\nDifferent contents")
        self.assertEqual(self.margin.run("list").stdout, "")
        missing = self.margin.run("close", str(other), check=False)
        self.assertNotEqual(missing.returncode, 0)
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")
        first = self.margin.run("serve", str(self.document)).stdout.strip()
        second = self.margin.run("serve", str(other)).stdout.strip()
        listing = self.margin.run("list", "--long").stdout
        self.assertEqual(listing.count("Test"), 2)
        for document, url in ((self.document, first), (other, second)):
            self.assertIn(str(document.resolve()), listing)
            self.assertIn(url, listing)
            result = self.margin.run(
                "open", str(document.resolve()), cwd=self.root.parent
            )
            self.assertEqual(result.stdout.strip(), url)

        other.unlink()
        _ = self.margin.run("close", str(other))
        self.assertEqual(fetch(second)[0], 404)
        self.assertEqual(fetch(first)[0], 200)
        self.assertNotIn(str(other.resolve()), self.margin.run("list", "--long").stdout)
        _ = self.margin.run("close", self.document.name, cwd=self.root)
        self.assertIn("0 registered", self.margin.run("status").stdout)
        _ = self.margin.run("stop")
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")

    def test_compact_list_distinguishes_duplicate_paths_at_caller_width(self) -> None:
        prefix = "2026-12-18-120749-margin-"
        for topic in ("alpha", "beta"):
            report = self.root / (prefix + topic) / "docs" / self.document.name
            report.parent.mkdir(parents=True)
            _ = report.write_text("# A long verification report with a shared title")
            _ = self.margin.run("serve", str(report))

        self.margin.env["COLUMNS"] = "120"
        wide = self.margin.run("list").stdout
        self.assertIn("…/" + prefix + "alpha/docs/verification.md", wide)
        self.assertNotIn("http://", wide)
        self.assertNotIn(str(self.root.resolve()), wide)
        self.margin.env["COLUMNS"] = "42"
        lines = self.margin.run("list").stdout.splitlines()
        self.assertEqual(len(lines), 3)
        self.assertEqual(lines[0].split(), ["ID", "TITLE", "LOCATION"])
        for line in lines:
            self.assertLessEqual(len(line), 42)
        self.assertTrue(lines[1].startswith("@2  A long"))
        self.assertIn("beta", lines[1])
        self.assertIn("alpha", lines[2])
        self.assertIn(
            "@2  A long verification report", self.margin.run("list", "--long").stdout
        )

    def test_clipped_groups_keep_distinct_locations(self) -> None:
        def register(time_stamp: str, topic: str) -> Path:
            report = self.root / f"2026-12-18-{time_stamp}-{topic}" / self.document.name
            report.parent.mkdir()
            _ = report.write_text(
                "# Verification of Markdown links in the command-line interface"
            )
            _ = self.margin.run("serve", str(report))
            return report

        def check_locations(columns: int, count: int) -> None:
            self.margin.env["COLUMNS"] = str(columns)
            rows = self.margin.run("list").stdout.splitlines()[1:]
            self.assertEqual(len(rows), count)
            self.assertLessEqual(max(map(len, rows)), columns)
            self.assertEqual(len({row.split()[-1] for row in rows}), count)
            self.assertIn("links", rows[-2])
            self.assertIn("titles", rows[-1])

        topics = ("fix-markdown-command-line-titles", "fix-markdown-command-line-links")
        for topic in topics:
            _ = register("120749", topic)
        extra = register("120749", "add-item")
        check_locations(42, 3)
        _ = self.margin.run("close", str(extra))
        for topic in topics:
            _ = register("142017", topic)
        check_locations(80, 4)

    def test_listed_unicode_path_round_trips_without_terminal_escapes(self) -> None:
        report = self.root / "Review\u00a0A\u202f👩\u200d💻.md"
        _ = report.write_text("# Heading\x1b[31m")
        url = self.margin.run("serve", str(report)).stdout
        self.assertNotIn("\x1b", self.margin.run("list").stdout)
        listing = self.margin.run("list", "--long").stdout
        self.assertNotIn("\x1b", listing)
        path = listing.splitlines()[1].removeprefix("  ")
        self.assertEqual(path, str(report.resolve()))
        self.assertEqual(self.margin.run("open", path).stdout, url)
        _ = self.margin.run("close", path)
        self.assertEqual(self.margin.run("list").stdout, "")

    def test_ids_survive_reordering_and_are_never_reassigned(self) -> None:
        other = self.root / "other" / self.document.name
        other.parent.mkdir()
        _ = other.write_text(self.document.read_text())
        first = self.margin.run("serve", str(self.document)).stdout
        self.assertEqual(self.margin.run("open", str(self.document)).stdout, first)
        second = self.margin.run("serve", str(other)).stdout
        self.assertEqual(self.margin.run("open", "@1").stdout, first)
        status, _ = post_json(
            comments_url(second.strip()), {"action": "add", "comment": COMMENT}
        )
        self.assertEqual(status, 200)
        self.assertIn("Say which plan.", self.margin.run("prompt", "@2").stdout)
        self.assertEqual(self.margin.run("prompt", "@1").stdout, "")
        _ = self.margin.run("close", "@1")
        self.assertEqual(fetch(first.strip())[0], 404)
        fresh = self.margin.run("serve", str(self.document)).stdout
        self.assertNotEqual(self.margin.run("close", "@1", check=False).returncode, 0)
        self.assertEqual(self.margin.run("open", "@3").stdout, fresh)
        self.assertEqual(self.margin.run("open", "@2").stdout, second)
        listing = self.margin.run("list").stdout
        self.assertLess(listing.index("@3"), listing.index("@2"))
        self.assertNotIn("@1", listing)
        other.unlink()
        self.assertNotEqual(self.margin.run("open", "@2", check=False).returncode, 0)
        _ = self.margin.run("close", "@2")

    def test_ids_never_fall_back_to_filenames_or_start_a_server(self) -> None:
        _ = (self.root / "@1").write_text("literal")
        for command in ("open", "prompt", "close"):
            result = self.margin.run(command, "@1", cwd=self.root, check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("not registered", result.stderr)
        self.assertEqual(self.margin.run("status").stdout, "stopped\n")
        url = self.margin.run("open", "./@1", cwd=self.root).stdout
        self.assertEqual(self.margin.run("open", "@1").stdout, url)
        _ = self.margin.run("close", "./@1", cwd=self.root)
        self.assertEqual(self.margin.run("list").stdout, "")

    def test_close_several_documents_despite_one_failure(self) -> None:
        other = self.root / "other.md"
        _ = other.write_text("# Other")
        keep = self.root / "keep.md"
        _ = keep.write_text("# Keep")
        for document in (self.document, other, keep):
            _ = self.margin.run("serve", str(document))

        result = self.margin.run("close", "@1", "@9", "@1", str(other), check=False)

        self.assertEqual(result.returncode, 1)
        self.assertEqual(len(result.stderr.splitlines()), 1)
        self.assertIn("not registered: @9", result.stderr)
        listing = self.margin.run("list").stdout.splitlines()[1:]
        self.assertEqual([line.split()[0] for line in listing], ["@3"])

    def test_close_listed_path_replaced_by_a_symlink(self) -> None:
        other = self.root / "other.md"
        _ = other.write_text("# Other")
        listed = str(self.document.resolve())
        old = self.margin.run("serve", listed).stdout.strip()
        keep = self.margin.run("serve", str(other)).stdout.strip()
        self.document.unlink()
        self.document.symlink_to(other)
        _ = self.margin.run("close", listed)
        self.assertEqual(fetch(old)[0], 404)
        self.assertEqual(fetch(keep)[0], 200)

    def test_stop_cannot_drop_a_concurrent_registration(self) -> None:
        path = str(self.document)
        _ = self.margin.run("serve", path)
        _ = self.margin.run("close", path)
        with ThreadPoolExecutor(2) as pool:
            stop = pool.submit(self.margin.run, "stop", check=False)
            registration = self.margin.run("serve", path, check=False)
            stopped = stop.result()
        if registration.returncode == 0:
            self.assertEqual(fetch(registration.stdout.strip())[0], 200)
        else:
            self.assertEqual(registration.stdout, "")
            self.assertEqual(stopped.returncode, 0)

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
