"""Comments margin stores for a document, through its HTTP interface.

Each test starts margin on a document in a fresh Git repository, or outside
any repository with $XDG_STATE_HOME pointing into the test's temporary tree.
"""

from __future__ import annotations

import json
import subprocess
import tempfile
import threading
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import cast, final, override
from urllib.parse import urljoin, urlsplit

from .support import fetch, post_json, sibling, start_margin

COMMENT = {
    "quote": "the plan",
    "prefix": "This is ",
    "suffix": ".",
    "line_hint": 3,
    "body": "Say which plan.",
}


def comments_url(url: str) -> str:
    """Return the comments URL of the document at URL."""
    return sibling(url, urlsplit(url).path, "margin=comments")


def comment_list(answer: object) -> list[dict[str, object]]:
    """Return the comments of a successful comments answer."""
    return cast(list[dict[str, object]], cast(dict[str, object], answer)["comments"])


def git(repository: Path, *arguments: str) -> str:
    """Run git in REPOSITORY with a fixed identity and return its stdout."""
    return subprocess.run(
        [
            "git",
            "-C",
            str(repository),
            "-c",
            "user.name=Test",
            "-c",
            "user.email=test@example.com",
            *arguments,
        ],
        check=True,
        capture_output=True,
        text=True,
    ).stdout


@final
class RepositoryCommentTests(unittest.TestCase):
    """Comments on docs/plan.md, committed in a Git repository."""

    repository: Path
    document: Path
    url: str
    store_file: Path

    @override
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repository = Path(temporary.name) / "repo"
        (self.repository / "docs").mkdir(parents=True)
        self.document = self.repository / "docs" / "plan.md"
        _ = self.document.write_text("# Plan\n\nThis is the plan.\n")
        _ = git(self.repository, "init", "-q")
        _ = git(self.repository, "add", ".")
        _ = git(self.repository, "commit", "-q", "-m", "plan")

        margin, url = start_margin(self.document)
        self.addCleanup(margin.stop)
        self.url = comments_url(url)
        self.store_file = self.repository / ".agent/margin/docs/plan.md.json"

    def add_comment(self) -> dict[str, object]:
        status, answer = post_json(self.url, {"action": "add", "comment": COMMENT})
        self.assertEqual(status, 200, answer)
        return comment_list(answer)[-1]

    def test_lists_no_comments_and_creates_nothing_before_the_first(self) -> None:
        status, _, body = fetch(self.url)

        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), {"comments": []})
        self.assertFalse((self.repository / ".agent").exists())

    def test_adds_an_open_comment_to_the_ignored_store(self) -> None:
        added = self.add_comment()

        stored = json.loads(self.store_file.read_text())
        self.assertEqual(stored["version"], 1)
        self.assertEqual(stored["document"], "docs/plan.md")
        self.assertEqual(stored["comments"], [added])
        self.assertEqual(added["status"], "open")
        self.assertEqual(added["quote"], "the plan")
        self.assertEqual(git(self.repository, "status", "--porcelain"), "")

        _, _, body = fetch(self.url)
        self.assertEqual(json.loads(body), {"comments": [added]})

    def test_resolves_reopens_and_deletes_a_comment(self) -> None:
        comment_id = self.add_comment()["id"]

        _, resolved = post_json(
            self.url, {"action": "set-status", "id": comment_id, "status": "resolved"}
        )
        self.assertEqual(comment_list(resolved)[0]["status"], "resolved")
        stored = json.loads(self.store_file.read_text())
        self.assertEqual(stored["comments"][0]["status"], "resolved")

        _, reopened = post_json(
            self.url, {"action": "set-status", "id": comment_id, "status": "open"}
        )
        self.assertEqual(comment_list(reopened)[0]["status"], "open")

        _, deleted = post_json(self.url, {"action": "delete", "id": comment_id})
        self.assertEqual(comment_list(deleted), [])
        self.assertEqual(json.loads(self.store_file.read_text())["comments"], [])

    def test_refuses_requests_it_cannot_carry_out(self) -> None:
        comment_id = self.add_comment()["id"]
        requests: list[object] = [
            {"action": "add", "comment": {**COMMENT, "body": "  "}},
            {"action": "add", "comment": {**COMMENT, "line_hint": "3"}},
            {"action": "set-status", "id": comment_id, "status": "done"},
            {"action": "delete", "id": "missing"},
            {"action": "rename"},
            ["add"],
        ]

        for request in requests:
            with self.subTest(request=request):
                status, answer = post_json(self.url, request)
                self.assertEqual(status, 400)
                self.assertIn("error", cast(dict[str, object], answer))

        stored = json.loads(self.store_file.read_text())
        self.assertEqual(
            [comment["id"] for comment in stored["comments"]], [comment_id]
        )

    def test_never_overwrites_a_file_it_cannot_parse(self) -> None:
        self.store_file.parent.mkdir(parents=True)
        _ = self.store_file.write_text("{ not json")

        listed, _, _ = fetch(self.url)
        added, _ = post_json(self.url, {"action": "add", "comment": COMMENT})

        self.assertEqual(listed, 400)
        self.assertEqual(added, 400)
        self.assertEqual(self.store_file.read_text(), "{ not json")

    def test_keeps_comments_of_other_documents_apart(self) -> None:
        other = self.repository / "other.md"
        _ = other.write_text("# Other\n")
        _ = self.add_comment()

        status, _, body = fetch(
            sibling(
                self.url,
                urlsplit(self.url).path.replace("docs/plan.md", "other.md"),
                "margin=comments",
            )
        )

        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), {"comments": []})


@final
class StateHomeCommentTests(unittest.TestCase):
    def test_concurrent_saves_through_overlapping_registrations(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            document = root / "plan.md"
            _ = document.write_text("This is the plan.")
            other = root / "other.md"
            _ = other.write_text("[Plan](plan.md)")
            margin, url = start_margin(document)
            try:
                linked = urljoin(
                    margin.run("serve", str(other)).stdout.strip(), "plan.md"
                )
                self.assertNotEqual(url, linked)
                ready = threading.Barrier(2, timeout=5)

                def save(target: str) -> None:
                    for index in range(8):
                        comment = {**COMMENT, "body": f"{target} {index}"}
                        _ = ready.wait()
                        status, _ = post_json(
                            comments_url(target), {"action": "add", "comment": comment}
                        )
                        self.assertEqual(status, 200)

                with ThreadPoolExecutor(2) as pool:
                    _ = list(pool.map(save, (url, linked)))
                _, _, body = fetch(comments_url(url))
                self.assertCountEqual(
                    [c["body"] for c in comment_list(json.loads(body))],
                    [f"{target} {i}" for target in (url, linked) for i in range(8)],
                )
            finally:
                margin.stop()

    def test_stores_comments_outside_a_repository_under_xdg_state_home(self) -> None:
        with tempfile.TemporaryDirectory() as folder:
            notes = Path(folder) / "notes"
            notes.mkdir()
            document = notes / "note.md"
            _ = document.write_text("# Note\n\nthe plan\n")
            state_home = Path(folder) / "state"
            margin, url = start_margin(document, {"XDG_STATE_HOME": str(state_home)})
            try:
                status, answer = post_json(
                    comments_url(url), {"action": "add", "comment": COMMENT}
                )
            finally:
                margin.stop()

            self.assertEqual(status, 200, answer)
            resolved = document.resolve()
            store_file = state_home / "margin" / f"{resolved.relative_to('/')}.json"
            stored = json.loads(store_file.read_text())
            self.assertEqual(stored["document"], str(resolved))
            self.assertEqual(len(stored["comments"]), 1)


if __name__ == "__main__":
    _ = unittest.main()
