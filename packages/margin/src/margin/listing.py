"""Terminal views of the active documents, in registration order."""

from __future__ import annotations

import unicodedata
from collections import Counter, defaultdict
from os.path import commonprefix
from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from margin.registry import Registration


def display(value: str) -> str:
    """Escape terminal controls and forged line breaks in titles and filenames."""
    return "".join(
        ascii(c)[1:-1] if unicodedata.category(c) in {"Cc", "Cs", "Zl", "Zp"} else c
        for c in value
    )


def details(entries: list[Registration], origin: str) -> str:
    """Include the complete path and browser link for each registration."""
    return "\n\n".join(
        f"{entry.report_id}  {display(entry.title())}\n  {display(str(entry.path))}\n  {entry.url(origin)}"
        for entry in entries
    )


def compact(entries: list[Registration], columns: int) -> str:
    """Fit the caller's terminal, sharing spare space between title and location."""
    if len(entries) == 0:
        return ""
    ids = ["ID", *(entry.report_id for entry in entries)]
    titles = ["TITLE", *(display(entry.title()) for entry in entries)]
    locations = _locations(entries)
    id_width = max(map(len, ids))
    available = max(13, columns - id_width - 4)
    title_width = min(
        max(map(_width, titles)),
        max(available // 2, available - max(map(_width, locations))),
        available - 8,
    )
    labels = ["LOCATION", *_fit_locations(locations, available - title_width)]
    rows: list[str] = []
    for report_id, title, location in zip(ids, titles, labels, strict=True):
        title = _clip(title, title_width)
        padding = " " * (title_width - _width(title))
        rows.append(f"{report_id:<{id_width}}  {title}{padding}  {location}")
    return "\n".join(rows)


def _locations(entries: list[Registration]) -> list[str]:
    """Show parent/file, adding ancestors when paths share that suffix."""
    paths = [entry.path.parts[1:] for entry in entries]
    counts = Counter(parts[-n:] for parts in paths for n in range(2, len(parts) + 1))
    locations: list[str] = []
    for parts in paths:
        depth = 2
        while depth < len(parts) and counts[parts[-depth:]] > 1:
            depth += 1
        tail = "/".join(parts[-depth:])
        prefix = "/" if depth >= len(parts) else "…/"
        locations.append(prefix + display(tail))
    return locations


def _fit_locations(locations: list[str], width: int) -> list[str]:
    """Keep both the group and the distinguishing part of each path visible."""
    paths = locations.copy()
    while True:
        labels = [_clip(path, width) for path in paths]
        groups: dict[str, list[int]] = defaultdict(list)
        for index, label in enumerate(labels):
            groups[label].append(index)
        if len(groups) == len(paths):
            return labels

        # A shared timestamp can hide a second difference further along.
        # Keep context from each group, then check the new labels together.
        shared = commonprefix(paths)
        changed = False
        for group in groups.values():
            if len(group) == 1:
                continue
            prefix = commonprefix([paths[i] for i in group])
            context = _clip(prefix.removeprefix(shared), width // 2)
            replacement = "…" + context
            if len(replacement) >= len(prefix):
                continue
            for i in group:
                paths[i] = replacement + paths[i].removeprefix(prefix)
            changed = True
        if not changed:
            # Prefer a wrapped path to indistinguishable locations.
            return locations


def _width(value: str) -> int:
    return sum(
        2 if unicodedata.east_asian_width(c) in {"W", "F"} else 1
        for c in value
        if unicodedata.combining(c) == 0 and unicodedata.category(c) != "Cf"
    )


def _clip(value: str, limit: int) -> str:
    if _width(value) <= limit:
        return value
    used = 0
    for index, character in enumerate(value):
        used += _width(character)
        if used >= limit:
            return value[:index] + "…"
    return value
