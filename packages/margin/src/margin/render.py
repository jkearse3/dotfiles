"""Render a Markdown document as a complete HTML page."""

from __future__ import annotations

import html
from importlib import resources
from typing import TYPE_CHECKING

from markdown_it import MarkdownIt
from mdit_py_plugins.footnote import footnote_plugin
from mdit_py_plugins.front_matter import front_matter_plugin
from mdit_py_plugins.tasklists import tasklists_plugin

if TYPE_CHECKING:
    from collections.abc import Sequence

    from markdown_it.renderer import RendererHTML
    from markdown_it.token import Token
    from markdown_it.utils import EnvType, OptionsDict

# Served by the server at this fixed path; the page loads it before page.js.
MERMAID_SCRIPT_PATH = "/-/mermaid.min.js"


def render_page(markdown_text: str, *, label: str) -> str:
    """Return a standalone HTML page showing MARKDOWN_TEXT.

    LABEL names the document in the page header, such as its path relative to
    the served root. Relative links and images resolve against the URL the
    page is served at, so serve it beside its attachments. Mermaid fences
    become ``<pre class="mermaid">`` blocks that page.js draws in the browser;
    raw HTML in the document is escaped, not rendered.
    """
    parser = _markdown_parser()
    tokens = parser.parse(markdown_text)
    body = parser.renderer.render(tokens, parser.options, {})
    heading = _first_heading(tokens)
    title = label if heading is None else heading

    return _PAGE_TEMPLATE.format(
        title=html.escape(title),
        label=html.escape(label),
        style=_asset_text("page.css"),
        script=_asset_text("page.js"),
        mermaid_script=MERMAID_SCRIPT_PATH,
        body=body,
    )


def _markdown_parser() -> MarkdownIt:
    # CommonMark plus the GitHub extensions specs and notes use; html stays
    # off so a document cannot inject script into the page.
    parser = (
        MarkdownIt("commonmark", {"html": False})
        .enable(["table", "strikethrough"])
        .use(front_matter_plugin)
        .use(footnote_plugin)
        .use(tasklists_plugin)
    )
    parser.add_render_rule("fence", _render_fence)
    return parser


def _render_fence(
    renderer: RendererHTML,
    tokens: Sequence[Token],
    idx: int,
    options: OptionsDict,
    env: EnvType,
) -> str:
    token = tokens[idx]
    info_words = token.info.split()
    if len(info_words) > 0 and info_words[0] == "mermaid":
        return f'<pre class="mermaid">{html.escape(token.content)}</pre>\n'
    return renderer.fence(tokens, idx, options, env)


def _first_heading(tokens: Sequence[Token]) -> str | None:
    for index, token in enumerate(tokens[:-1]):
        if token.type == "heading_open" and token.tag == "h1":
            return tokens[index + 1].content
    return None


def _asset_text(name: str) -> str:
    return resources.files("margin").joinpath(name).read_text(encoding="utf-8")


_PAGE_TEMPLATE = """<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{title}</title>
<style>
{style}
</style>
</head>
<body>
<header class="margin-header">{label}</header>
<main class="margin-document">
{body}
</main>
<script src="{mermaid_script}"></script>
<script>
{script}
</script>
</body>
</html>
"""
