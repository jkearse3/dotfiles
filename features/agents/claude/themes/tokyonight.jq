# Claude Code has no Markdown-specific theme keys. The markdown-replies mod
# shares these colors with the corresponding parts of Claude Code's UI.
def color($name): .[$name] // error("Unknown Tokyo Night color: \($name)");

{
  name: "Tokyo Night",
  base: "dark-ansi",
  overrides: {
    text: color("fg"),
    planMode: color("green1"), # headings and links
    merged: color("blue5"),    # inline code
    warning: color("orange"),
    # Codex uses terminal colors for list numbers and quotes.
    suggestion: "ansi:blueBright",
    success: "ansi:green"
  }
}
