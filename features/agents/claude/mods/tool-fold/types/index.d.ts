declare module "claude-code" {
  interface PluginState {
    "tool-fold": {
      // Per tool row, keyed by tool_use_id: whether the person opened it.
      isOpen: StateFamily<boolean>;
      // Whether folding is switched off for the session (`/tool-fold off`).
      isOff: boolean;
    };
  }
}
