// The hint line text, or null until the session has measured itself.
export type StatuslineLine = string | null;

// The main loop's reasoning effort as its last model request asked for it:
// `level` null on a model that takes no effort, the whole value null before the
// first request.
export type StatuslineEffort = { level: string | null } | null;

declare module "claude-code" {
  interface PluginState {
    statusline: { line: StatuslineLine; effort: StatuslineEffort };
  }
}
