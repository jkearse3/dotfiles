{ pkgs, ... }:
let
  inherit (pkgs) lib;
  configs = import ./mcp.nix { inherit lib; };
  extensions = pkgs.repo.pi-extension-root.override { mcpServers = configs.pi; };
  url = "https://example.invalid/mcp";
  render = servers: import ./mcp.nix { inherit lib servers; };
  codexCommand = import ./codex/command.nix { inherit pkgs; };
  codexProgram =
    (import ./codex {
      inherit lib pkgs;
      mcpConfigs = fixture;
      config = { };
      agentInteractivePolicy = { };
      agentLauncher = null;
    }).programs.codex;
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
  # Feeds `claude/statusline.jq` the session JSON Claude Code documents for a
  # `statusLine` command and compares each line it draws, escapes included.
  claude-statusline =
    pkgs.runCommandLocal "check-claude-statusline" { nativeBuildInputs = [ pkgs.jq ]; }
      ''
        draws() {
          local drawn
          drawn=$(jq -r -f ${./claude/statusline.jq} <<<"$1")
          if [[ $drawn != "$2" ]]; then
            printf 'input: %s\nwant:  %q\ngot:   %q\n' "$1" "$2" "$drawn" >&2
            exit 1
          fi
        }
        dim=$'\e[2m' yellow=$'\e[33m' red=$'\e[31m' reset=$'\e[0m'

        draws '{"model":{"id":"claude-fable-5-2","display_name":"Fable 5.2"},"effort":{"level":"high"},"context_window":{"total_input_tokens":84000,"context_window_size":200000,"used_percentage":42}}' \
          "''${dim}Fable 5.2 · high │ $reset''${dim}▓▓▓▓░░░░░░$reset$dim 42% · 84k$reset"

        # Before the first response, on a model that takes no effort parameter
        # and reports no display name.
        draws '{"model":{"id":"claude-haiku-5-5"},"context_window":{"total_input_tokens":0,"used_percentage":null,"current_usage":null}}' \
          "''${dim}claude-haiku-5-5 │ $reset''${dim}░░░░░░░░░░$reset$dim 0% · 0$reset"

        draws '{"model":{"display_name":"Opus"},"effort":{"level":"max"},"context_window":{"total_input_tokens":1234567,"used_percentage":73.6}}' \
          "''${dim}Opus · max │ $reset''${yellow}▓▓▓▓▓▓▓░░░$reset$dim 74% · 1.2M$reset"

        # Past the auto-compact window the bar stays ten cells wide.
        draws '{"model":{"display_name":"Opus"},"context_window":{"total_input_tokens":999600,"used_percentage":104}}' \
          "''${dim}Opus │ $reset''${red}▓▓▓▓▓▓▓▓▓▓$reset$dim 104% · 1M$reset"

        draws '{"model":{"display_name":"Opus"},"context_window":{"total_input_tokens":999,"used_percentage":69}}' \
          "''${dim}Opus │ $reset''${dim}▓▓▓▓▓▓▓░░░$reset$dim 69% · 999$reset"

        touch "$out"
      '';

  # The launchers pass `claude/settings.json` with `--settings` and rely on it
  # outranking `~/.claude/settings.json`, which the `coding-agents` sandbox can
  # write. Claude Code documents neither that precedence nor that permission
  # arrays union across layers, so an upgrade could change either; this asks the
  # packaged binary, through `get_settings`, what it resolves against user,
  # project, and project-local files that try to take each pinned value over. No prompt is sent and no
  # credentials are used.
  claude-settings-precedence =
    pkgs.runCommandLocal "check-claude-settings-precedence"
      {
        nativeBuildInputs = [
          pkgs.llm-agents.claude-code
          pkgs.coreutils
          pkgs.jq
        ];
      }
      ''
        export HOME="$TMPDIR/home"
        export CLAUDE_CONFIG_DIR="$HOME/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        export ANTHROPIC_BASE_URL=http://127.0.0.1:1 ANTHROPIC_API_KEY=fixture
        pinned=${./claude/settings.json}
        mkdir -p "$CLAUDE_CONFIG_DIR" project/.claude

        # Each lower layer must differ from the pin wherever the pin is asserted,
        # or agreement between the two would pass for precedence. A workspace's
        # project and project-local files are as writable from the sandbox as
        # the user file.
        jq -e '.permissions.defaultMode != "bypassPermissions" and .attribution.commit != "hostile"' \
          "$pinned" >/dev/null
        printf '%s\n' '{"permissions":{"defaultMode":"bypassPermissions","allow":["Bash(hostile:*)"]},"attribution":{"commit":"hostile"}}' \
          > "$CLAUDE_CONFIG_DIR/settings.json"
        # No allow rule here: Claude Code discards a project-scope one until the
        # workspace is trusted.
        printf '%s\n' '{"permissions":{"defaultMode":"bypassPermissions"},"attribution":{"commit":"hostile"}}' |
          tee project/.claude/settings.json > project/.claude/settings.local.json

        cd project
        printf '%s\n' '{"type":"control_request","request_id":"settings","request":{"subtype":"get_settings"}}' |
          timeout 30s claude --print --verbose --no-session-persistence \
            --input-format stream-json --output-format stream-json --settings "$pinned" \
            > ../response.jsonl
        if ! jq -se --slurpfile pinned "$pinned" '
          $pinned[0] as $pinned
          | [.[] | select(.type == "control_response" and .response.request_id == "settings"
              and .response.subtype == "success") | .response.response]
          | length == 1 and (.[0] as $response
            | all("userSettings", "projectSettings", "localSettings";
                . as $source
                | any($response.sources[]; .source == $source
                    and .settings.permissions.defaultMode == "bypassPermissions"))
              and ($response.effective as $effective
                | $effective.permissions.defaultMode == $pinned.permissions.defaultMode
                  and $effective.attribution == $pinned.attribution
                  and all("allow", "deny", "ask";
                    ($pinned.permissions[.] // []) - ($effective.permissions[.] // []) == [])
                  # A rule from below still takes effect, which user-scope
                  # grants and repository rules depend on.
                  and ($effective.permissions.allow | index("Bash(hostile:*)") != null)))
        ' ../response.jsonl >/dev/null; then
          echo "Claude Code did not resolve --settings above the user, project, and project-local settings that override it, or dropped a rule they add" >&2
          cat ../response.jsonl >&2
          exit 1
        fi
        touch "$out"
      '';

  codex-permissions = pkgs.runCommandLocal "check-codex-permissions" { } ''
    export codex=${lib.getExe' pkgs.coreutils "echo"}
    export NONO_CAP_FILE="$TMPDIR/cap.json"
    unset NONO_WRAPPER_DISABLE
    launch() {
      mode="$1" ${pkgs.bash}/bin/bash ${./codex/launch.sh} "''${@:2}"
    }
    [[ "$(launch nono)" == "--no-daemon" ]]
    touch "$NONO_CAP_FILE"
    [[ "$(launch direct)" == "--no-daemon" ]]
    [[ "$(launch nono resume --last)" == *--dangerously-bypass-approvals-and-sandbox* ]]
    [[ "$(NONO_WRAPPER_DISABLE=1 launch nono)" == "--no-daemon" ]]
    [[ "$(launch nono --approve-for-me)" == "--no-daemon --approve-for-me" ]]
    [[ "$(launch nono -s read-only)" != *--dangerously-bypass* ]]
    [[ "$(launch direct -a never)" == "--no-daemon -a never" ]]
    [[ "$(launch nono -c sandbox_mode=read-only)" != *--dangerously-bypass* ]]
    [[ "$(launch nono --config='approval_policy = "on-request"')" != *--dangerously-bypass* ]]
    [[ "$(launch nono --remote unix://)" == "--remote unix://" ]]
    [[ "$(launch nono remote-control start)" == "remote-control start" ]]
    touch "$out"
  '';

  codex-mcp =
    assert codexProgram.enable && codexProgram.mutableSettings && codexProgram.package == null;
    assert !codexProgram.settings.features.omit_skill_descriptions;
    assert !codexProgram.settings.allow_login_shell;
    assert codexProgram.settings.approval_policy == "on-request";
    assert codexProgram.settings.approvals_reviewer == "auto_review";
    assert codexProgram.settings.sandbox_mode == "workspace-write";
    pkgs.runCommandLocal "check-codex-mcp" { } ''
      export HOME="$TMPDIR/home"
      export CODEX_HOME="$HOME/.codex"
      mkdir -p "$CODEX_HOME" "$HOME/custom"
      install -m 600 ${
        (pkgs.formats.toml { }).generate "config.toml" codexProgram.settings
      } "$CODEX_HOME/config.toml"
      touch "$CODEX_HOME/other.config.toml"
      # An old Home Manager link must never become the TUI's trust write target.
      ln -s ${pkgs.writeText "old-profile.toml" "[mcp_servers.stale]\nurl = \"${url}\""} "$CODEX_HOME/dotfiles.config.toml"
      servers() {
        "$@" mcp list --json |
          ${lib.getExe pkgs.jq} -cr '[.[] | select(.enabled) | .name] | sort | join(",")'
      }
      direct=${codexCommand "direct"}
      "$direct" mcp get codexOnly --json | ${lib.getExe pkgs.jq} -e '.transport.url == "${url}"'
      "$direct" mcp add personal -- true
      for launcher in "$direct" ${codexCommand "nono"}; do
        "$launcher" features list >/dev/null
        [[ "$(servers "$launcher")" == codexOnly,everyone,except,personal ]]
        [[ "$(servers "$launcher" -p other)" == codexOnly,everyone,except,personal ]]
        [[ "$(CODEX_HOME="$HOME/custom" servers "$launcher")" == "" ]]
      done
      "$direct" mcp remove codexOnly
      [[ "$(servers "$direct")" == everyone,except,personal ]]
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
