"""The private management page. All links stay relative to the browser's origin."""

from __future__ import annotations

from html import escape
from importlib import resources
from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from margin.registry import Registration


def render_index(entries: list[Registration], index_path: str) -> str:
    """Render a snapshot with one dismissal form per registration token."""
    style = resources.files("margin").joinpath("index.css").read_text(encoding="utf-8")
    rows = "".join(_row(entry, index_path) for entry in entries)
    if len(entries) == 0:
        rows = """<li class="empty">
        <strong>No active documents</strong>
        <p>Run <code>margin serve FILE</code> and refresh this list.</p>
        </li>"""
    count = len(entries)
    return f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Documents · Margin</title>
<style>{style}</style>
</head>
<body>
<header><strong>MARGIN</strong> Documents</header>
<main>
<div class="toolbar">
<h1>Active documents <span>{count}</span></h1>
<a href="{index_path}"><span aria-hidden="true">↻</span> Refresh</a>
</div>
<ul>{rows}</ul>
</main>
</body>
</html>
"""


def _row(entry: Registration, index_path: str) -> str:
    path = escape(str(entry.path))
    title = escape(entry.title())
    if entry.path.is_file():
        label = f'<a href="{entry.url()}">{title}</a>'
    else:
        label = f"<strong>{title}</strong> <span>Unavailable</span>"
    return f"""
<li>
<div>
{label}
<code>{path}</code>
</div>
<form action="{index_path}/dismiss/{entry.token}" method="post">
<button aria-label="Dismiss {path}" title="Remove this link and keep the file">Dismiss</button>
</form>
</li>"""
