import type { ThemeKey } from "claude-code";

/**
 * Use the keys assigned in themes/tokyonight.jq so changing the theme
 * with /theme also recolors replies.
 */
export const palette = {
  heading: "planMode",
  emphasis: "text",
  code: "merged",
  link: "planMode",
  bullet: "text",
  number: "suggestion",
  quote: "success",
} as const satisfies Record<string, ThemeKey>;
