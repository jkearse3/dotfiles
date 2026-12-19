{
  pkgs,
  fixture,
  url,
}:
let
  inherit (pkgs) lib;
  codexCommand = import ./command.nix { inherit pkgs; };
  codexProgram =
    (import ./. {
      inherit lib pkgs;
      mcpConfigs = fixture;
      config = { };
      agentInteractivePolicy = { };
      agentLauncher = null;
    }).programs.codex;
in
{
  codex-permissions = pkgs.runCommandLocal "check-codex-permissions" { } ''
    export codex=${lib.getExe' pkgs.coreutils "echo"}
    export NONO_CAP_FILE="$TMPDIR/cap.json"
    unset NONO_WRAPPER_DISABLE
    launch() {
      mode="$1" ${pkgs.bash}/bin/bash ${./launch.sh} "''${@:2}"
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
}
