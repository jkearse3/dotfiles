{
  pkgs,
  fixture,
  url,
}:
let
  inherit (pkgs) lib;
  configs = import ./mcp.nix { inherit lib; };
  extensions = pkgs.repo.pi-extension-root.override { mcpServers = configs.pi; };
  render = servers: import ./mcp.nix { inherit lib servers; };
  rejected = servers: !(builtins.tryEval (render servers).pi).success;
  credentialed = {
    url = "https://mcp.exa.ai/mcp";
    allow = [ "pi" ];
    pi.optionalHeaders.x-api-key = "EXA_API_KEY";
  };
in
{
  mcp-clients =
    pkgs.runCommandLocal "check-mcp-clients"
      {
        nativeBuildInputs = [
          pkgs.llm-agents.claude-code
          pkgs.llm-agents.opencode
          pkgs.llm-agents.pi
          pkgs.jq
        ];
      }
      ''
        export HOME="$TMPDIR/home"
        export XDG_CONFIG_HOME="$HOME/.config"
        export CLAUDE_CONFIG_DIR="$HOME/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        export PI_CODING_AGENT_DIR="$HOME/.pi/agent"
        export PI_SKIP_VERSION_CHECK=1
        mkdir -p mods/dotfiles-mcp/.claude-plugin "$XDG_CONFIG_HOME/opencode" "$PI_CODING_AGENT_DIR/extensions"

        cp ${pkgs.writeText "plugin.json" (builtins.toJSON configs.claude)} mods/dotfiles-mcp/.claude-plugin/plugin.json
        claude plugin validate "$PWD/mods/dotfiles-mcp" --strict
        # The launchers name the folder that holds the plugins, not each plugin,
        # and rely on Claude Code loading its children.
        CLAUDE_CODE_PLUGIN_DIRS="$PWD/mods" claude plugin list --json |
          jq -e --arg path "$PWD/mods/dotfiles-mcp" 'any(.[]; .enabled and .installPath == $path)'

        config="$XDG_CONFIG_HOME/opencode/opencode.jsonc"
        cp ${pkgs.writeText "opencode.jsonc" (builtins.toJSON configs.opencode)} "$config"
        opencode api get /api/config --standalone |
          jq -e --slurpfile expected "$config" \
            '[.[].info.mcp.servers? // {} | keys[]] == ($expected[0].mcp.servers | keys)'

        # A rejected registration does not abort Pi. Inspect accepted servers
        # and their unresolved header references after session_start.
        ln -s ${extensions}/shared-mcp "$PI_CODING_AGENT_DIR/extensions/shared-mcp"
        cat > "$PI_CODING_AGENT_DIR/extensions/probe.ts" <<'EOF'
        import { writeFileSync } from "node:fs";
        export default function probe(pi) {
          pi.on("session_shutdown", () => {
            const headers = pi.getMcpServers().map(s => [s.name, s.config.headers ?? {}]);
            writeFileSync("registered.json", JSON.stringify(Object.fromEntries(headers)));
          });
        }
        EOF
        servers=${extensions}/shared-mcp/servers.json
        check_pi() {
          rm -f registered.json
          echo '{"type":"get_commands"}' | pi --mode rpc --no-session >/dev/null
          jq -e --slurpfile expected "$servers" --argjson keyed "$1" '
            . == ($expected[0] | map_values(
              if $keyed then (.optionalHeaders // {} | map_values("$" + "{" + . + "}"))
              else {} end
            ))' registered.json
        }
        variables=$(jq -r '.[].optionalHeaders[]?' "$servers")
        for variable in $variables; do unset "$variable"; done
        check_pi false
        for variable in $variables; do export "$variable=disposable"; done
        check_pi true
        touch "$out"
      '';

  mcp =
    assert rejected { test = { }; };
    assert rejected {
      test = {
        inherit url;
        allow = "pi";
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.timeout = 0;
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.timeout = "60";
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.exposure = "invisible";
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.optionalHeaders = [ ];
      };
    };
    assert rejected {
      test = {
        inherit url;
        allow = [ ];
        pi.toolExposure.search = "invisible";
      };
    };
    assert fixture.pi.everyone == { inherit url; };
    assert rejected {
      renamed = credentialed // {
        inherit url;
      };
    };
    assert rejected {
      renamed = credentialed // {
        pi.optionalHeaders.x-api-key = "OTHER_KEY";
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.url = "https://other.invalid";
      };
    };
    assert rejected {
      test = {
        inherit url;
        pi.oauth = {
          clientId = "test";
          clientSecret = "\${EXA_API_KEY}";
        };
      };
    };
    assert rejected { test.url = "${url}/\${EXA_API_KEY}"; };
    assert rejected { test.url = "${url}/{env:EXA_API_KEY}"; };
    assert (render { renamed = credentialed; }).pi.renamed.optionalHeaders.x-api-key == "EXA_API_KEY";
    assert (render { renamed = credentialed; }).claude.mcpServers == { };
    assert (render { renamed = credentialed; }).codex.mcp_servers == { };
    assert
      (render {
        excluded = {
          inherit url;
          deny = [ "codex" ];
        };
      }).codex.mcp_servers == { };
    assert fixture.codex.mcp_servers.everyone == { inherit url; };
    assert
      (render {
        test = {
          inherit url;
          pi.timeout = 20;
        };
      }).opencode.mcp.servers.test == {
        inherit url;
        type = "remote";
      };
    assert builtins.attrNames fixture.claude.mcpServers == [ "everyone" ];
    assert
      builtins.attrNames fixture.opencode.mcp.servers == [
        "everyone"
        "except"
      ];
    assert
      builtins.attrNames fixture.pi == [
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
