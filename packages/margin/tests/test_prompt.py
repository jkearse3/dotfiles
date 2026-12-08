"""`margin prompt` and the page's copy of the same message.

Each test writes a comment file in margin's documented format into a fresh Git
repository's store, then reads the message back.
"""

from __future__ import annotations

import json
import subprocess
import tempfile
import unittest
from pathlib import Path
from typing import final, override
from urllib.parse import urlsplit

from .support import fetch, sibling, start_margin, stop_margin

DOCUMENT = """\
# Plan

The server binds the loopback address only.

It **never** listens elsewhere.

The server binds the loopback address only.
"""


def comment(
    quote: str,
    body: str,
    *,
    line_hint: int | None,
    status: str = "open",
    prefix: str = "",
    suffix: str = "",
) -> dict[str, object]:
    """Return a stored comment with QUOTE, BODY, LINE_HINT, and STATUS.

    PREFIX and SUFFIX are the context the page stored around QUOTE.
    """
    return {
        "id": f"id-{abs(hash((quote, body))) % 10**8}",
        "created": "2026-12-08T09:30:00+00:00",
        "quote": quote,
        "prefix": prefix,
        "suffix": suffix,
        "line_hint": line_hint,
        "body": body,
        "status": status,
    }


def run_prompt(document: Path) -> subprocess.CompletedProcess[str]:
    """Run `margin prompt DOCUMENT` and return its result."""
    return subprocess.run(
        ["margin", "prompt", str(document)],
        capture_output=True,
        text=True,
        check=False,
    )


@final
class PromptTests(unittest.TestCase):
    """The message for docs/plan.md in a Git repository."""

    repository: Path
    document: Path

    @override
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repository = Path(temporary.name) / "repo"
        (self.repository / "docs").mkdir(parents=True)
        self.document = self.repository / "docs" / "plan.md"
        _ = self.document.write_text(DOCUMENT)
        _ = subprocess.run(["git", "init", "-q", str(self.repository)], check=True)

    def store(self, *comments: dict[str, object]) -> None:
        file = self.repository / ".agent/margin/docs/plan.md.json"
        file.parent.mkdir(parents=True, exist_ok=True)
        content = {
            "version": 1,
            "document": "docs/plan.md",
            "comments": list(comments),
        }
        _ = file.write_text(json.dumps(content))

    def test_lists_open_comments_with_lines_and_quotes(self) -> None:
        self.store(
            comment("loopback address", "Name the interface.", line_hint=7),
            comment("Plan", "Already fine.", line_hint=1, status="resolved"),
            comment(
                "It never listens elsewhere.",
                "Say how this is enforced.\nA test, maybe?",
                line_hint=5,
            ),
        )

        result = run_prompt(self.document)

        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            result.stdout,
            f"Review comments on `{self.document.resolve()}`, each quoting the "
            "passage it is about:\n"
            "\n"
            "1. Line 7:\n"
            "   > loopback address\n"
            "   Name the interface.\n"
            "\n"
            "2. Near line 5:\n"
            "   > It never listens elsewhere.\n"
            "   Say how this is enforced.\n"
            "   A test, maybe?\n",
        )

    def test_names_the_occurrence_whose_context_matches(self) -> None:
        _ = self.document.write_text(
            "# Tokens\n"
            "\n"
            "We rotate the token daily.\n"
            "\n"
            "The service checks each request\n"
            "against the current token,\n"
            "and refuses an expired one.\n"
            "When a token leaks,\n"
            "Then it must rotate the token daily.\n"
        )
        # The page stores the line the paragraph starts on, nearer the first
        # occurrence; the stored context names the second.
        self.store(
            comment(
                "rotate the token daily",
                "Why daily?",
                line_hint=5,
                prefix="ses an expired one.\nWhen a token leaks,\nThen it must ",
                suffix=".",
            )
        )

        result = run_prompt(self.document)

        self.assertIn("1. Line 9:\n", result.stdout)

    def test_gives_the_stored_line_when_the_context_no_longer_matches(
        self,
    ) -> None:
        self.store(
            comment(
                "loopback address",
                "Name the interface.",
                line_hint=3,
                prefix="The client dials the ",
                suffix=" first.",
            )
        )

        result = run_prompt(self.document)

        self.assertIn("1. Near line 3:\n", result.stdout)

    def test_prints_nothing_when_no_comment_is_open(self) -> None:
        self.store(comment("Plan", "Fine.", line_hint=1, status="resolved"))

        result = run_prompt(self.document)

        self.assertEqual(result.returncode, 0)
        self.assertEqual(result.stdout, "")
        self.assertIn("no open comments", result.stderr)

    def test_fails_on_a_comment_file_it_cannot_parse(self) -> None:
        file = self.repository / ".agent/margin/docs/plan.md.json"
        file.parent.mkdir(parents=True)
        _ = file.write_text("{ not json")

        result = run_prompt(self.document)

        self.assertEqual(result.returncode, 1)
        self.assertIn("is not a margin comment file", result.stderr)

    def test_page_serves_the_same_message(self) -> None:
        self.store(comment("loopback address", "Name the interface.", line_hint=3))
        process, url = start_margin(self.document)
        self.addCleanup(stop_margin, process)

        status, content_type, body = fetch(
            sibling(url, urlsplit(url).path, "margin=prompt")
        )

        self.assertEqual(status, 200)
        self.assertEqual(content_type, "text/plain; charset=utf-8")
        self.assertEqual(body.decode(), run_prompt(self.document).stdout)


if __name__ == "__main__":
    _ = unittest.main()
