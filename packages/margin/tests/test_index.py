"""Exercise the private document index against the installed Margin command."""

from __future__ import annotations

import re
import tempfile
import unittest
import urllib.error
import urllib.request
from pathlib import Path
from typing import final, override
from urllib.parse import urljoin, urlsplit

from .support import Margin, fetch, post_json, sibling
from .test_comments import COMMENT, comments_url


@final
class IndexTests(unittest.TestCase):
    margin: Margin
    document: Path
    index: str

    @override
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.document = Path(directory.name) / "verification.md"
        _ = self.document.write_text("# Review\n\nThis is the plan.\n")
        self.margin = Margin()
        self.addCleanup(self.margin.stop)
        self.index = self.margin.run("open").stdout.strip()

    def page(self) -> str:
        """Refresh the original index URL."""
        status, _, body = fetch(self.index)
        self.assertEqual(status, 200)
        return body.decode()

    def dismiss(self, action: str) -> None:
        """Post a form, following the redirect back to the index."""
        request = urllib.request.Request(urljoin(self.index, action), data=b"")
        with urllib.request.urlopen(request) as response:
            self.assertEqual(response.geturl(), self.index)

    def test_browser_and_cli_agree_on_duplicate_names_and_missing_files(self) -> None:
        self.assertIn("No active documents", self.page())
        other = self.document.parent / "two & three" / self.document.name
        other.parent.mkdir()
        _ = other.write_text(self.document.read_text())
        first = self.margin.run("serve", str(self.document)).stdout.strip()
        second = self.margin.run("serve", str(other)).stdout.strip()
        page = self.page()
        self.assertEqual(page.count(">Review</a>"), 2)
        self.assertIn(str(self.document.resolve()), page)
        self.assertIn("two &amp; three/verification.md", page)
        for url in (first, second):
            self.assertIn(f'href="{urlsplit(url).path}"', page)
        _ = self.margin.run("close", str(self.document))
        other.unlink()
        missing = self.page()
        self.assertNotIn(str(self.document.resolve()), missing)
        self.assertIn("Unavailable", missing)
        self.dismiss(re.findall(r'<form action="([^"]+)"', missing)[0])
        self.assertEqual(self.margin.run("list").stdout, "")
        self.assertIn("No active documents", self.page())
        _ = self.margin.run("serve", str(self.document))
        self.assertIn(str(self.document.resolve()), self.page())

    def test_stale_dismissal_cannot_close_a_new_registration(self) -> None:
        path = str(self.document)
        old = self.margin.run("serve", path).stdout.strip()
        action = re.findall(r'<form action="([^"]+)"', self.page())[0]
        status, _ = post_json(comments_url(old), {"action": "add", "comment": COMMENT})
        self.assertEqual(status, 200)
        _ = self.margin.run("close", path)
        fresh = self.margin.run("serve", path).stdout.strip()
        self.dismiss(action)
        self.assertEqual(fetch(old)[0], 404)
        self.assertEqual(fetch(fresh)[0], 200)
        self.assertIn(b"Say which plan.", fetch(comments_url(fresh))[2])
        self.dismiss(re.findall(r'<form action="([^"]+)"', self.page())[0])
        self.assertEqual(fetch(fresh)[0], 404)
        self.assertNotEqual(self.margin.run("open", "@2", check=False).returncode, 0)
        self.assertIn("Say which plan.", self.margin.run("prompt", path).stdout)

    def test_report_token_cannot_list_or_dismiss(self) -> None:
        _ = self.document.write_text("# <script>bad()</script>\n")
        report = self.margin.run("serve", str(self.document)).stdout.strip()
        token = urlsplit(report).path.split("/")[1]
        fake_index = sibling(report, "/-/documents/" + token)
        self.assertEqual(fetch(fake_index)[0], 404)
        request = urllib.request.Request(fake_index + "/dismiss/" + token, data=b"")
        with self.assertRaises(urllib.error.HTTPError) as error:
            _ = urllib.request.urlopen(request)
        self.assertEqual(error.exception.code, 404)
        error.exception.close()
        self.assertNotIn(urlsplit(self.index).path, fetch(report)[2].decode())
        self.assertIn("&lt;script&gt;bad()&lt;/script&gt;", self.page())
        self.assertEqual(fetch(report)[0], 200)
