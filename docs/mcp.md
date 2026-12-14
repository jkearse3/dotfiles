# MCP server scopes

Declare a global server under `servers` at the top of `features/agents/mcp.nix`
with an HTTPS `url`. Omit selectors for all three clients, or use **one** of
`allow` or `deny` with names from `claude`, `opencode`, `pi`. For example:

```nix
example = {
  url = "https://example.org/mcp";
  deny = [ "claude" ];
  pi.timeout = 30;
};
```

Use literal URLs. The registry accepts `timeout`, `exposure`, `toolExposure` and
`optionalHeaders` under `pi`. Claude and OpenCode use their native defaults.
Pi's `optionalHeaders` maps header names to environment variable names approved
for that exact URL in `allowedHeaders` in the same file.

Nix checks every declaration, including excluded servers. Use positive whole
seconds for `timeout`. Server and tool exposure accept `codemode`, `deferred`,
`direct` or `hidden`. A `null` selector or Pi field counts as omitted.
`nix flake check` also validates the generated plugin with Claude, loads
OpenCode's config and checks Pi's registrations.

Run `nix run .#switch-home` and open a fresh session. Removing a declaration
retires the managed registration. Keep secrets out of URLs and the registry.

| Client      | Managed                                     | Personal experiments                                                                   | Sign in            |
| ----------- | ------------------------------------------- | -------------------------------------------------------------------------------------- | ------------------ |
| Claude Code | `dotfiles-mcp` plugin in the installed mods | `claude mcp add --scope user --transport http NAME URL`                                | `/mcp`             |
| OpenCode    | `~/.config/opencode/opencode.jsonc`         | `opencode mcp add NAME --global --url URL` writes the writable sibling `opencode.json` | `/mcps`            |
| Pi          | `shared-mcp` extension                      | `pi mcp add NAME --url URL` writes `~/.pi/agent/mcp.json`                              | interactive `/mcp` |

Claude's plugin registrations use `plugin:dotfiles-mcp:NAME`; overriding
`CLAUDE_MODS_DIR` replaces the installed set. OpenCode's native web search
already uses Exa. Pi shell MCP commands only see file entries. Interactive
changes to extension servers last for the session.

Superlogical belongs only to this checkout: `.mcp.json`,
`.opencode/opencode.json` and `.pi/mcp.json`. Approve project configuration in
the client as needed.

## Migration

Keep one configured source per endpoint, including disabled entries. Use
distinct names for experiments (`-` and `_` can collide). Inspect project
overrides too.

- Claude: a native registration can hide a plugin until disabled. To restrict an
  existing global Superlogical registration to this project, confirm the project
  URL and intentionally run `claude mcp remove --scope user superlogical`. This
  deletes local OAuth credentials; expect to sign in again. Check for
  project-local `linear-server` registrations before enabling shared Linear.
- Pi: after switching, compare the complete `exa` and `linear` entries in
  `~/.pi/agent/mcp.json` with the former `features/agents/pi/mcp.json`. File
  entries win. Before retiring unchanged entries with `pi mcp remove NAME`,
  check trusted projects for partial overrides such as `{"enabled":false}`. They
  require a file-backed global entry. Keep that entry and exclude Pi, or migrate
  to complete project definitions. Preserve edited entries for review. Rolling
  back to a generation with the old merger may restore these entries.
- OpenCode: JSONC wins name collisions. Remove an experimental entry only from
  the writable JSON file or it can reappear when a declaration is retired.
