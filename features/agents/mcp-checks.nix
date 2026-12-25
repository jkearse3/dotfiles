{
  pkgs,
  fixture,
  url,
}:
let
  inherit (pkgs) lib;
  configs = import ./mcp.nix { inherit lib; };
  render = servers: import ./mcp.nix { inherit lib servers; };
  rejected = servers: !(builtins.tryEval (builtins.deepSeq (render servers) true)).success;
in
{
  mcp-clients =
    pkgs.runCommandLocal "check-mcp-clients"
      {
        nativeBuildInputs = [
          pkgs.llm-agents.claude-code
          pkgs.llm-agents.opencode
          pkgs.jq
        ];
      }
      ''
        export HOME="$TMPDIR/home"
        export XDG_CONFIG_HOME="$HOME/.config"
        export CLAUDE_CONFIG_DIR="$HOME/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        mkdir -p mods/dotfiles-mcp/.claude-plugin "$XDG_CONFIG_HOME/opencode"

        cp ${pkgs.writeText "plugin.json" (builtins.toJSON configs.claude)} mods/dotfiles-mcp/.claude-plugin/plugin.json
        claude plugin validate "$PWD/mods/dotfiles-mcp" --strict
        # The launchers name the folder that holds the plugins, not each plugin,
        # and rely on Claude Code loading its children.
        CLAUDE_CODE_PLUGIN_DIRS="$PWD/mods" claude plugin list --json |
          jq -e --arg path "$PWD/mods/dotfiles-mcp" 'any(.[]; .enabled and .installPath == $path)'

        config="$XDG_CONFIG_HOME/opencode/opencode.jsonc"
        cp ${pkgs.writeText "opencode.jsonc" (import ./opencode/config.nix configs.opencode)} "$config"
        opencode api get /api/config --standalone |
          jq -e --slurpfile expected "$config" \
            '[.[].info.mcp.servers? // {} | keys[]] == ($expected[0].mcp.servers | keys)'
        touch "$out"
      '';

  mcp =
    assert rejected { test = { }; };
    assert rejected {
      test = {
        inherit url;
        allow = "opencode";
      };
    };
    assert rejected {
      test = {
        inherit url;
        allow = [ ];
        headers.x-api-key = "OTHER_KEY";
      };
    };
    assert rejected { test.url = "${url}/\${EXA_API_KEY}"; };
    assert rejected { test.url = "${url}/{env:EXA_API_KEY}"; };
    assert
      (render {
        excluded = {
          inherit url;
          deny = [ "codex" ];
        };
      }).codex.mcp_servers == { };
    assert fixture.codex.mcp_servers.everyone == { inherit url; };
    assert
      fixture.opencode.everyone == {
        inherit url;
        type = "remote";
      };
    assert builtins.attrNames fixture.claude.mcpServers == [ "everyone" ];
    assert
      builtins.attrNames fixture.opencode == [
        "everyone"
        "except"
        "only"
      ];
    assert rejected {
      bad = {
        inherit url;
        deny = [ "cluade" ];
      };
    };
    assert rejected {
      bad = {
        inherit url;
        allow = [ ];
        deny = [ ];
      };
    };
    assert rejected {
      a-b = { inherit url; };
      a_b = { inherit url; };
    };
    import ./opencode/check-mcp-layers.nix { inherit pkgs url; };
}
