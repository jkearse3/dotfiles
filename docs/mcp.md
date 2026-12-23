# MCP server scopes

Declare a global server under `servers` at the top of `features/agents/mcp.nix`
with an HTTPS `url`. Omit selectors for all four clients, or use **one** of
`allow` or `deny` with names from `claude`, `codex`, `opencode`, `pi`. For
example:

```nix
example = {
  url = "https://example.org/mcp";
  deny = [ "claude" ];
  pi.timeout = 30;
};
```

Use literal URLs. The registry accepts `timeout`, `exposure`, `toolExposure` and
`optionalHeaders` under `pi`. Claude, Codex and OpenCode use their native
defaults. Pi's `optionalHeaders` maps header names to environment variable names
approved for that exact URL in `allowedHeaders` in the same file.

Nix checks every declaration, including excluded servers. Use positive whole
seconds for `timeout`. Server and tool exposure accept `codemode`, `deferred`,
`direct` or `hidden`. A `null` selector or Pi field counts as omitted.
`nix flake check` also validates the generated plugin with Claude, loads a
fixture with Codex, loads OpenCode's config and checks Pi's registrations.

Run `nix run .#switch-home` and open a fresh session. Removing a declaration
retires the managed registration automatically in Claude Code, OpenCode and Pi.
Keep secrets out of URLs and the registry.

| Client      | Managed                                     | Personal experiments                                                                   | Sign in                |
| ----------- | ------------------------------------------- | -------------------------------------------------------------------------------------- | ---------------------- |
| Claude Code | `dotfiles-mcp` plugin in the installed mods | `claude mcp add --scope user --transport http NAME URL`                                | `/mcp`                 |
| Codex       | Merged into `~/.codex/config.toml`          | `codex mcp add NAME --url URL` writes `~/.codex/config.toml`                           | `codex mcp login NAME` |
| OpenCode    | `~/.config/opencode/opencode.jsonc`         | `opencode mcp add NAME --global --url URL` writes the writable sibling `opencode.json` | `/mcps`                |
| Pi          | `shared-mcp` extension                      | `pi mcp add NAME --url URL` writes `~/.pi/agent/mcp.json`                              | interactive `/mcp`     |

Claude's plugin registrations use `plugin:dotfiles-mcp:NAME`; overriding
`CLAUDE_MODS_DIR` replaces the installed set. OpenCode's native web search
already uses Exa. Pi shell MCP commands only see file entries. Interactive
changes to extension servers last for the session.

Home Manager merges the declared Codex URLs, `allow_login_shell` and
`features.omit_skill_descriptions` into writable `~/.codex/config.toml` at each
switch. Codex keeps personal servers, project trust and other undeclared
settings. The merge rewrites TOML, so comments and formatting may change.
Clients and profiles that read this file inherit the settings. A custom
`CODEX_HOME` uses its own config. Use distinct server names to avoid merging
personal credentials with a managed URL.

To retire a Codex server, remove it from the registry or exclude Codex, switch
home, then run `codex mcp remove NAME` on each affected machine. Removing the
declaration alone leaves its last value in the file. Removing only the local
entry lets the next switch restore it.

Superlogical belongs only to this checkout: `.mcp.json`, `.codex/config.toml`,
`.opencode/opencode.json` and `.pi/mcp.json`. Approve project configuration in
the client as needed.

Add Linear in the projects that use it. In OpenCode, use a distinct Linear
server name per repo and keep that name across its worktrees to reuse the repo's
sign-in.

## Overlapping registrations

Keep one configured source per endpoint, including disabled entries. Use
distinct names for experiments (`-` and `_` can collide). Inspect project
overrides too.

- Claude: a native registration can hide a plugin until disabled. To restrict an
  existing global Superlogical registration to this project, confirm the project
  URL and intentionally run `claude mcp remove --scope user superlogical`. This
  deletes local OAuth credentials; expect to sign in again.
- Pi: an entry in `~/.pi/agent/mcp.json` wins over the managed one. A partial
  project override in `.pi/mcp.json`, such as `{"enabled":false}`, requires a
  file-backed global entry; otherwise write a complete project definition.
- OpenCode: JSONC wins name collisions. Remove an experimental entry only from
  the writable JSON file or it can reappear when a declaration is retired.
