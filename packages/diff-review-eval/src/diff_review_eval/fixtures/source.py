"""The shape of a fixture's review target."""

from dataclasses import dataclass


@dataclass(frozen=True)
class FixtureSource:
    """A fixture repository's two revisions, as file text by repository-relative path.

    `base` is every file of the base revision. `target` is every file the target
    revision adds or rewrites on top of it; the target removes nothing.
    `description` is the target revision's description before `commit-message
    format` wraps it.
    """

    base: dict[str, str]
    target: dict[str, str]
    description: str
