{ pkgs, url }:
pkgs.runCommandLocal "check-mcp-layers"
  {
    nativeBuildInputs = [
      pkgs.llm-agents.opencode
      pkgs.jq
    ];
  }
  ''
    export HOME="$TMPDIR/home"
    export XDG_CONFIG_HOME="$HOME/.config"
    config="$XDG_CONFIG_HOME/opencode"
    mkdir -p "$config"
    personal="$config/opencode.json"
    seed() { bash ${./seed-config.sh} "$personal"; }
    ln -s "$HOME/unexpected" "$personal"
    seed
    test -L "$personal" && test ! -e "$HOME/unexpected" || exit 1
    unlink "$personal"
    seed
    jq -e '. == {}' "$personal"
    ln -s ${
      pkgs.writeText "managed.jsonc" (
        builtins.toJSON {
          mcp.servers.shared = {
            type = "remote";
            inherit url;
            disabled = true;
          };
        }
      )
    } "$config/opencode.jsonc"
    opencode mcp add experiment --global --url http://127.0.0.1:1/experiment
    jq -e '.mcp.servers | keys == ["experiment"]' "$personal"
    cp "$personal" original
    check_servers() {
      seed
      cmp original "$personal"
      # The build sandbox disallows a listening service. Standalone uses
      # stdio; query the config loader rather than a cold MCP listing.
      opencode api get /api/config --standalone |
        jq -e --argjson names "$1" '[.[].info.mcp.servers? // {} | keys[]] == $names'
    }
    check_servers '["experiment","shared"]'
    unlink "$config/opencode.jsonc"
    check_servers '["experiment"]'
    cmp original "$personal"
    touch "$out"
  ''
