"""Turn a document's open comments into one message for a coding agent."""

from __future__ import annotations

from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from pathlib import Path

    from margin.comments import Comment

# Characters of stored context an occurrence must still match; the value and
# the rule that uses it are anchor.js's MIN_MATCHED_CONTEXT and locateQuote.
_MIN_MATCHED_CONTEXT = 8


def compose_prompt(document: Path, comments: list[Comment]) -> str:
    """Return a Markdown message listing DOCUMENT's open comments.

    It names DOCUMENT by absolute path, so an agent in any directory can find
    it, then gives each open comment in creation order: the source line of its
    passage, the passage quoted, and the comment. The line is that of the
    occurrence of the quote in the file's source chosen by the page's rule
    (anchor.js): enough of the stored context must still match, then more
    context wins, then nearness to the stored line. The quote and its context
    are stored as the page renders them, so Markdown markup inside or beside
    the quote can leave no occurrence qualifying, or rarely choose one other
    than the passage the page highlights. When no occurrence qualifies, the
    stored line, if any, is given marked approximate. Resolved comments are
    left out. Returns "" when no comment is open.
    """
    open_comments = [comment for comment in comments if comment.status == "open"]
    if len(open_comments) == 0:
        return ""

    source = document.read_text(encoding="utf-8", errors="replace")
    lines = [
        (
            f"Review comments on `{document.resolve()}`, each quoting the passage "
            "it is about:"
        ),
    ]
    for number, comment in enumerate(open_comments, start=1):
        lines.append("")
        lines.append(f"{number}. {_location(source, comment)}")
        lines.extend(
            f"   > {line}".rstrip() for line in comment.quote.strip().splitlines()
        )
        lines.extend(
            f"   {line}".rstrip() for line in comment.body.strip().splitlines()
        )
    return "\n".join(lines) + "\n"


def _location(source: str, comment: Comment) -> str:
    line = _quote_line(source, comment)
    if line is not None:
        return f"Line {line}:"
    if comment.line_hint is not None:
        return f"Near line {comment.line_hint}:"
    return "Location unknown:"


def _quote_line(source: str, comment: Comment) -> int | None:
    # The 1-based line of the occurrence of the quote in SOURCE that
    # locateQuote in anchor.js would pick, or None when none qualifies.
    quote = comment.quote.strip()
    if quote == "":
        return None
    # Whitespace stripped from the quote sits between it and its context.
    prefix = comment.prefix + comment.quote[: comment.quote.index(quote)]
    suffix = comment.quote[comment.quote.index(quote) + len(quote) :] + comment.suffix
    min_context = min(_MIN_MATCHED_CONTEXT, len(prefix) + len(suffix))
    hint = 1 if comment.line_hint is None else comment.line_hint

    best: tuple[int, int] | None = None  # (context, line)
    start = source.find(quote)
    while start != -1:
        end = start + len(quote)
        context = _shared_suffix_length(source[:start], prefix) + _shared_prefix_length(
            source[end:], suffix
        )
        line = source.count("\n", 0, start) + 1
        if context >= min_context and (
            best is None
            or context > best[0]
            or (context == best[0] and abs(line - hint) < abs(best[1] - hint))
        ):
            best = (context, line)
        start = source.find(quote, start + 1)
    return None if best is None else best[1]


def _shared_prefix_length(a: str, b: str) -> int:
    length = 0
    while length < len(a) and length < len(b) and a[length] == b[length]:
        length += 1
    return length


def _shared_suffix_length(a: str, b: str) -> int:
    length = 0
    while (
        length < len(a)
        and length < len(b)
        and a[len(a) - 1 - length] == b[len(b) - 1 - length]
    ):
        length += 1
    return length
