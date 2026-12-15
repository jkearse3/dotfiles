{ pkgs, ... }:
let
  inherit (pkgs) lib;
  configs = import ./mcp.nix { inherit lib; };
  extensions = pkgs.repo.pi-extension-root.override { mcpServers = configs.pi; };
  url = "https://example.invalid/mcp";
  render = servers: import ./mcp.nix { inherit lib servers; };
  codexProfile =
    mcpConfigs:
    let
      files = (import ./codex/mcp.nix { inherit pkgs mcpConfigs; }).home.file;
      profile = files.".codex/dotfiles.config.toml";
    in
    assert profile.force;
    assert !(files ? ".codex/config.toml");
    profile.source;
  fixture = render {
    everyone = { inherit url; };
    only = {
      inherit url;
      allow = [ "pi" ];
    };
    except = {
      inherit url;
      deny = [ "claude" ];
    };
    codexOnly = {
      inherit url;
      allow = [ "codex" ];
    };
  };
  rejected = servers: !(builtins.tryEval (render servers).pi).success;
  credentialed = {
    url = "https://mcp.exa.ai/mcp";
    allow = [ "pi" ];
    pi.optionalHeaders.x-api-key = "EXA_API_KEY";
  };
in
{
  codex-permissions = pkgs.runCommandLocal "check-codex-permissions" { } ''
    export codex=${lib.getExe' pkgs.coreutils "echo"}
    export NONO_CAP_FILE="$TMPDIR/cap.json"
    unset NONO_WRAPPER_DISABLE
    launch() {
      mode="$1" ${pkgs.bash}/bin/bash ${./codex/launch.sh} "''${@:2}"
    }
    [[ "$(launch nono)" == *--approve-for-me* ]]
    touch "$NONO_CAP_FILE"
    [[ "$(launch direct)" == *--approve-for-me* ]]
    [[ "$(launch nono resume --last)" == *--dangerously-bypass-approvals-and-sandbox* ]]
    [[ "$(NONO_WRAPPER_DISABLE=1 launch nono)" == *--approve-for-me* ]]
    [[ "$(launch nono -s read-only)" != *--dangerously-bypass* ]]
    [[ "$(launch direct -a never)" != *--approve-for-me* ]]
    [[ "$(launch nono -c sandbox_mode=read-only)" != *--dangerously-bypass* ]]
    [[ "$(launch nono --config='approval_policy = "on-request"')" != *--dangerously-bypass* ]]
    [[ "$(launch nono --remote unix://)" == "--remote unix://" ]]
    [[ "$(launch nono remote-control start)" == "remote-control start" ]]
    touch "$out"
  '';

  codex-mcp = pkgs.runCommandLocal "check-codex-mcp" { } ''
    export HOME="$TMPDIR/home"
    export CODEX_HOME="$HOME/.codex"
    mkdir -p "$CODEX_HOME"
    export codex=${lib.getExe pkgs.llm-agents.codex}
    printf '[mcp_servers.personal]\nurl = "${url}"\n' > "$CODEX_HOME/config.toml"
    cp "$CODEX_HOME/config.toml" original
    touch "$CODEX_HOME/other.config.toml"
    profile="$CODEX_HOME/dotfiles.config.toml"
    servers() {
      mode="$1" ${pkgs.bash}/bin/bash ${./codex/launch.sh} "''${@:2}" mcp list --json |
        ${lib.getExe pkgs.jq} -cr '[.[] | select(.transport.url == "${url}" and .enabled) | .name] | sort | join(",")'
    }
    ln -s ${codexProfile fixture} "$profile"
    for launcher in direct nono; do
      [[ "$(servers "$launcher")" == codexOnly,everyone,except,personal ]]
      [[ "$(servers "$launcher" -p other)" == personal ]]
      [[ "$(servers "$launcher" -pother)" == personal ]]
      [[ "$(servers "$launcher" --profile other)" == personal ]]
      [[ "$(servers "$launcher" --profile=other)" == personal ]]
    done
    ln -sfn ${
      codexProfile (render {
        renamed = credentialed;
      })
    } "$profile"
    [[ "$(servers direct)" == personal ]]
    cmp original "$CODEX_HOME/config.toml"
    touch "$out"
  '';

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
        mkdir -p plugin/.claude-plugin "$XDG_CONFIG_HOME/opencode" "$PI_CODING_AGENT_DIR/extensions"

        cp ${pkgs.writeText "plugin.json" (builtins.toJSON configs.claude)} plugin/.claude-plugin/plugin.json
        claude plugin validate "$PWD/plugin" --strict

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
        seed() { bash ${./opencode/seed-config.sh} "$personal"; }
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
      '';
}
