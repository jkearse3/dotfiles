# Claude Code mods

Each child folder is one mod: a Claude Code plugin whose behavior is a module of
function hooks. Home Manager installs this directory as a read-only store copy
at `~/.claude/mods`, so a mod change reaches normal sessions at the next switch.
The `claude` and `nono-claude` wrappers set `CLAUDE_CODE_PLUGIN_DIRS` to that
directory, and Claude Code loads every folder in it that holds
`.claude-plugin/plugin.json`. The wrappers replace any value the variable
already has; pass `--plugin-dir` to load another folder beside the mods.

A mod's layout:

```
<mod-name>/
  .claude-plugin/plugin.json   { "name": "<mod-name>", "version": "0.1.0", "description": "..." }
  hooks/hooks.json             { "modules": ["./register.tsx"] }
  hooks/register.tsx           export const register: Register = (on, options) => { ... }
  hooks/*.test.ts              tests run by `claude plugin test`
  types/index.d.ts             only for a mod that keeps `$.state`; named by "types" in plugin.json
  tsconfig.json                { "extends": "./.claude-plugin/types/tsconfig.json" }
```

No `package.json` is needed. Claude Code compiles the module itself and writes
the API declarations into `.claude-plugin/types/` at every load; that folder is
ignored.

## Developing

Set `CLAUDE_MODS_DIR` to a checkout's mods directory to load its mods in place
of the installed ones, without a switch:

```console
$ CLAUDE_MODS_DIR="$PWD/features/agents/claude/mods" claude
```

The installed copy is read-only, so Claude Code cannot write
`.claude-plugin/types/` there; it logs the failure at debug level and loads the
mod anyway.

## Reloading

An interactive session started with `CLAUDE_MODS_DIR` reloads a mod when a file
it already loads is saved. After renaming the module, pointing `hooks.json` at
another file, or adding a mod folder, run `/reload-plugins`.

## Checking

- `claude plugin validate <folder>` reports what the module hooks and calls and
  anything Claude Code would refuse.
- `tsc -p <folder>` type-checks the mod once Claude Code has loaded it from a
  checkout at least once.
- `claude plugin test <folder>` runs the tests. Through the `claude` wrapper it
  refuses to start, because the wrapper puts `--settings` before `plugin`; run
  it through the unwrapped binary instead.

The `plugin-authoring` skill carries the API reference and examples.
