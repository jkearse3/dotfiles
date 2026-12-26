import type { ThemeKey } from "claude-code";

/**
 * Use the keys assigned in themes/tokyonight.jq so changing the theme
 * with /theme also recolors replies.
 */
export const palette = {
  heading: "merged",
  strong: "claude",
  emphasis: "warning",
  code: "success",
  link: "planMode",
  bullet: "suggestion",
  number: "planMode",
  quote: "warning",
  tableHeader: "text",
} as const satisfies Record<string, ThemeKey>;
