"""The margin on PATH serving a document over local HTTP.

Each test reads the document's URL from stdout and uses disposable files
and stand-ins for browser openers.
"""

from __future__ import annotations

import os
import subprocess
import tempfile
import unittest
import urllib.request
from pathlib import Path
from typing import Literal, final, override
from urllib.parse import urlsplit

from .support import fetch, sibling, start_margin, stop_margin

DOCUMENT = """\
# Plan

| a | b |
| - | - |
| 1 | 2 |

![dot](img/dot.svg) [other](other.md) [top](../top.md)

<script>alert(1)</script>

```mermaid
flowchart TD
  A --> B
```
"""


@final
class ServeTests(unittest.TestCase):
    """margin serving docs/plan.md inside a jj working copy."""

    repository: Path
    process: subprocess.Popen[str]
    url: str
    token: str

    @override
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repository = Path(temporary.name) / "repo"
        (self.repository / ".jj").mkdir(parents=True)
        (self.repository / "docs" / "img").mkdir(parents=True)
        _ = (self.repository / "docs" / "plan.md").write_text(DOCUMENT)
        _ = (self.repository / "docs" / "other.md").write_text("# Other\n")
        _ = (self.repository / "docs" / "img" / "dot.svg").write_text("<svg/>")
        _ = (self.repository / "docs" / "package.nix").write_text("{ }\n")
        _ = (self.repository / "top.md").write_text("# Top\n")
        _ = (Path(temporary.name) / "secret.txt").write_text("outside")

        self.process, self.url = start_margin(self.repository / "docs" / "plan.md")
        self.addCleanup(stop_margin, self.process)
        self.token = urlsplit(self.url).path.split("/")[1]

    def test_renders_the_document_with_its_diagram_fence(self) -> None:
        status, content_type, body = fetch(self.url)

        self.assertEqual(status, 200)
        self.assertTrue(content_type.startswith("text/html"))
        page = body.decode()
        self.assertIn("<title>Plan</title>", page)
        self.assertIn('<table data-source-line="3">', page)
        self.assertIn(
            '<pre class="mermaid" data-source-line="11">flowchart TD\n  A --&gt; B\n</pre>',
            page,
        )
        self.assertIn('src="/-/mermaid.min.js"', page)

    def test_escapes_raw_html_in_the_document(self) -> None:
        _, _, body = fetch(self.url)

        self.assertNotIn("<script>alert(1)</script>", body.decode())

    def test_serves_the_mermaid_bundle(self) -> None:
        status, content_type, body = fetch(sibling(self.url, "/-/mermaid.min.js"))

        self.assertEqual(status, 200)
        self.assertTrue(content_type.startswith("text/javascript"))
        self.assertIn(b"mermaid", body)

    def test_serves_relative_attachments_and_renders_linked_markdown(self) -> None:
        image = fetch(sibling(self.url, f"/{self.token}/docs/img/dot.svg"))
        other = fetch(sibling(self.url, f"/{self.token}/docs/other.md"))
        top = fetch(sibling(self.url, f"/{self.token}/top.md"))
        source = fetch(sibling(self.url, f"/{self.token}/docs/package.nix"))

        self.assertEqual(image[:2], (200, "image/svg+xml"))
        self.assertIn(b"<title>Other</title>", other[2])
        self.assertIn(b"<title>Top</title>", top[2])
        self.assertEqual(source[:2], (200, "text/plain; charset=utf-8"))

    def test_sandboxes_attachments_but_not_the_page(self) -> None:
        _ = (self.repository / "docs" / "evil.html").write_text("<script></script>")

        with urllib.request.urlopen(
            sibling(self.url, f"/{self.token}/docs/evil.html")
        ) as attachment:
            attachment_headers = attachment.headers
        with urllib.request.urlopen(self.url) as page:
            page_headers = page.headers

        self.assertEqual(attachment_headers["Content-Security-Policy"], "sandbox")
        self.assertEqual(attachment_headers["X-Content-Type-Options"], "nosniff")
        self.assertIsNone(page_headers["Content-Security-Policy"])

    def test_refuses_paths_outside_the_repository(self) -> None:
        status, _, body = fetch(sibling(self.url, f"/{self.token}/../secret.txt"))
        encoded = fetch(sibling(self.url, f"/{self.token}/%2E%2E/secret.txt"))

        self.assertEqual(status, 404)
        self.assertNotIn(b"outside", body)
        self.assertEqual(encoded[0], 404)

    def test_refuses_requests_without_the_token(self) -> None:
        status, _, _ = fetch(sibling(self.url, "/docs/plan.md"))
        wrong, _, _ = fetch(sibling(self.url, "/not-the-token/docs/plan.md"))

        self.assertEqual(status, 404)
        self.assertEqual(wrong, 404)

    def test_reload_shows_edits_saved_since_the_page_opened(self) -> None:
        _ = fetch(self.url)
        _ = (self.repository / "docs" / "plan.md").write_text("# Revised\n")

        _, _, body = fetch(self.url)

        self.assertIn(b"<title>Revised</title>", body)


@final
class RootTests(unittest.TestCase):
    def test_serves_the_documents_directory_outside_a_repository(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            document = Path(folder) / "note.md"
            _ = document.write_text("# Note\n")
            process, url = start_margin(document)
            try:
                status, _, _ = fetch(url)
                self.assertEqual(urlsplit(url).path.split("/")[2:], ["note.md"])
                self.assertEqual(status, 200)
            finally:
                stop_margin(process)


@final
class BrowserTests(unittest.TestCase):
    def test_only_open_launches_a_browser(self) -> None:
        for command in ("serve", "open"):
            for through_rex in (False, True):
                with self.subTest(command=command, through_rex=through_rex):
                    self.check_opener(command, through_rex=through_rex)

    def check_opener(
        self, command: Literal["serve", "open"], *, through_rex: bool
    ) -> None:
        """Record opener arguments before the server handles its first request."""
        with tempfile.TemporaryDirectory() as folder:
            document = Path(folder) / "note.md"
            _ = document.write_text("# Note\n")
            opened = Path(folder) / "opened"
            opener = Path(folder) / ("rex" if through_rex else "browser")
            _ = opener.write_text(f'#!/bin/sh\nprintf "%s\\n" "$@" >> "{opened}"\n')
            opener.chmod(0o755)
            process, url = start_margin(
                document,
                {
                    "BROWSER": "" if through_rex else "browser %s",
                    "REX_BLOCK": "block:test" if through_rex else "",
                    "PATH": f"{folder}{os.pathsep}{os.environ['PATH']}",
                },
                command=command,
            )
            try:
                self.assertEqual(fetch(url)[0], 200)
                if command == "serve":
                    self.assertFalse(opened.exists())
                else:
                    expected = ["open", url] if through_rex else [url]
                    self.assertEqual(opened.read_text().splitlines(), expected)
            finally:
                stop_margin(process)


if __name__ == "__main__":
    _ = unittest.main()
