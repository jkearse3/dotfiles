"""A single-file fixture program, loaded by path as FILE.py:FUNCTION."""

from __future__ import annotations

import argparse
import sys
from dataclasses import dataclass


@dataclass(frozen=True)
class Settings:
    """Postponed annotations and a dataclass: loading needs sys.modules."""

    verbose: bool


def completion_parser() -> argparse.ArgumentParser:
    """The fixture's parser."""
    parser = argparse.ArgumentParser(prog="file-program")
    _ = parser.add_argument("--verbose", action="store_true", help="say more")
    return parser


if __name__ == "__main__":
    sys.exit("main ran")
