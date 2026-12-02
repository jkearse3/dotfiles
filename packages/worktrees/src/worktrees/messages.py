"""Wording shared by the commands' messages.

It covers the program name, English lists, and counted nouns.
"""

from __future__ import annotations

from collections.abc import Sequence

PROGRAM = "worktrees"


def joined(words: Sequence[str], conjunction: str) -> str:
    """Join WORDS as an English list ending in CONJUNCTION.

    With CONJUNCTION ``or``, one, two, and three words read ``A``, ``A or B``,
    and ``A, B, or C``.
    """
    if len(words) <= 2:
        return f" {conjunction} ".join(words)
    return f"{', '.join(words[:-1])}, {conjunction} {words[-1]}"


def counted_noun(number: int, noun: str) -> str:
    """Put NUMBER before NOUN, adding s unless NUMBER is 1.

    For example, ``1 program`` and ``2 programs``.
    """
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"
