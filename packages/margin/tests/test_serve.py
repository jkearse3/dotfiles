"""The margin on PATH serving a document over local HTTP.

Each test starts margin on a fresh temporary tree, with $BROWSER set to a
command that opens nothing, and reads the document's URL from its stdout.
"""

from __future__ import annotations

import os
import subprocess
import tempfile
import time
import unittest
import urllib.error
import urllib.request
from pathlib import Path
from typing import final, override
from urllib.parse import urlsplit, urlunsplit


def start_margin(
    document: Path, environment: dict[str, str] | None = None
) -> tuple[subprocess.Popen[str], str]:
    """Start margin on DOCUMENT and return the process and the URL it printed.

    $BROWSER is a command that opens nothing; ENVIRONMENT adds to or overrides
    the rest of the test's environment. The caller stops the process with
    stop_margin.
    """
    process = subprocess.Popen(
        ["margin", "open", str(document)],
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
    if not url:
        process.kill()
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
    try:
        with urllib.request.urlopen(url) as response:
            return response.status, response.headers["Content-Type"], response.read()
    except urllib.error.HTTPError as error:
        with error:
            return error.code, error.headers.get("Content-Type", ""), b""


def sibling(url: str, path: str) -> str:
    """Return URL with its path replaced by PATH."""
    parts = urlsplit(url)
    return urlunsplit((parts.scheme, parts.netloc, path, "", ""))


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
        self.assertIn("<table>", page)
        self.assertIn('<pre class="mermaid">flowchart TD\n  A --&gt; B\n</pre>', page)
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
class OpenTests(unittest.TestCase):
    def test_opens_through_rex_inside_rex_without_browser(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            document = Path(folder) / "note.md"
            _ = document.write_text("# Note\n")
            opened = Path(folder) / "opened"
            rex = Path(folder) / "bin" / "rex"
            rex.parent.mkdir()
            # Renamed into place, so the test never reads a half-written file.
            _ = rex.write_text(
                f'#!/bin/sh\nprintf "%s\\n" "$@" > "{opened}.new"\n'
                f'mv "{opened}.new" "{opened}"\n'
            )
            rex.chmod(0o755)

            process, url = start_margin(
                document,
                {
                    "BROWSER": "",
                    "REX_BLOCK": "block:test",
                    "PATH": f"{rex.parent}{os.pathsep}{os.environ['PATH']}",
                },
            )
            try:
                # margin opens the page only after printing its URL.
                deadline = time.monotonic() + 10
                while not opened.exists() and time.monotonic() < deadline:
                    time.sleep(0.05)
                self.assertEqual(opened.read_text(), f"open\n{url}\n")
            finally:
                stop_margin(process)


if __name__ == "__main__":
    _ = unittest.main()
