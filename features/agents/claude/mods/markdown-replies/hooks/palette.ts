import type { ThemeKey } from "claude-code";

/**
 * Every color the mod draws, as keys of Claude Code's theme, so the theme in
 * use decides the shade. Noted beside each is its color under an ANSI theme. A
 * plain name such as `green` is a fixed shade that ignores the theme, so the
 * type allows theme keys alone.
 */
export const palette = {
  heading: "suggestion", // blue
  strong: "merged", // magenta
  code: "success", // green
  link: "planMode", // cyan
  marker: "suggestion", // blue
  quote: "inactive", // white, which themes make a soft gray
} as const satisfies Record<string, ThemeKey>;
