"""Apply OpenCode's Markdown colors to Codex using Tokyo Night's palette."""

import json
import plistlib
import sys
from pathlib import Path

source = Path(sys.argv[1])
palette = json.loads((source / "palette.json").read_text())
theme = plistlib.loads((source / "tokyonight.tmTheme").read_bytes(), fmt=plistlib.FMT_XML)

# Codex looks up these scopes for replies. Later rules win at equal specificity,
# so the upstream rules for fenced code and language syntax stay intact.
for scope, color in {
    "markup.heading": "magenta",
    "markup.bold.markdown": "orange",
    "markup.italic.markdown": "yellow",
    "markup.inline.raw.string.markdown": "green",
    "markup.underline.link.markdown": "cyan",
    "markup.quote.markdown": "yellow",
    "markup.list.numbered.markdown": "cyan",
    "markup.list.unnumbered.markdown": "blue",
}.items():
    theme["settings"].append(
        {
            "scope": scope,
            "settings": {"foreground": palette[color]},
        }
    )

plistlib.dump(theme, sys.stdout.buffer, sort_keys=False)
