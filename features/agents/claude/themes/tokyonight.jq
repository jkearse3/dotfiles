# Claude Code has no Markdown-specific theme keys. The markdown-replies mod
# shares these colors with the corresponding parts of Claude Code's UI.
def color($name): .[$name] // error("Unknown Tokyo Night color: \($name)");

{
  name: "Tokyo Night",
  base: "dark-ansi",
  overrides: {
    text: color("fg"),
    merged: color("magenta"),  # headings
    claude: color("orange"),   # bold
    warning: color("yellow"),  # italics and quotes
    success: color("green"),   # inline code
    planMode: color("cyan"),   # links and list numbers
    suggestion: color("blue")  # bullets
  }
}
