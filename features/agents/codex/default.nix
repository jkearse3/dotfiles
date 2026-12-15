{
  agentInteractivePolicy,
  agentLauncher,
  config,
  lib,
  pkgs,
  ...
}:
let
  renderAgentsMarkdown = import ../renderAgentsMarkdown.nix { inherit lib; };
  mkAgentLaunchers = import ../mkAgentLaunchers.nix {
    inherit
      agentInteractivePolicy
      agentLauncher
      lib
      pkgs
      ;
    # Only Codex needs its sessions and file-backed credentials.
    mkNonoWrapper =
      args: config.nono.mkWrapper (args // { allow = [ "${config.home.homeDirectory}/.codex" ]; });
    mkSecretsWrapper = config.secrets.mkWrapper;
  };
  codexLaunchers = mkAgentLaunchers {
    name = "codex";
    command = lib.getExe pkgs.llm-agents.codex;
    secretEnvironment = null;
    # Select embedded mode explicitly: otherwise allow_login_shell triggers a
    # daemon fallback warning. Leave server selection to server-facing commands.
    setup = ''
      codex_defaults=(-c features.omit_skill_descriptions=false -c allow_login_shell=false)
      embedded=(--no-daemon)
      command_pending=true
      skip_value=false
      for arg in "$@"; do
        if "$skip_value"; then
          skip_value=false
          continue
        fi
        case "$arg" in
          --) break ;;
          --no-daemon) embedded=() ;;
          --remote|--remote=*|--cloud)
            embedded=()
            codex_defaults=()
            break
            ;;
          -c|--config|--enable|--disable|--remote-auth-token-env|--env|-i|--image|-m|--model|--local-provider|-p|--profile|-s|--sandbox|-C|--cd|--add-dir|-a|--ask-for-approval)
            skip_value=true ;;
          -*) ;;
          *)
            if "$command_pending"; then
              command_pending=false
              case "$arg" in
                agents|remote-control|app-server|queue)
                  embedded=()
                  codex_defaults=()
                  break ;;
              esac
            fi ;;
        esac
      done
      set -- "''${embedded[@]}" "''${codex_defaults[@]}" "$@"
    '';
  };
in
{
  imports = [ ../rules.nix ];

  home = {
    packages = [
      codexLaunchers.launcher
      codexLaunchers.nonoLauncher
    ];

    # Codex discovers the shared ~/.agents/skills tree directly.
    file.".codex/AGENTS.md".text = renderAgentsMarkdown {
      title = "Codex Instructions";
      registries = [
        {
          name = "shared";
          sources = config.agents.rules;
        }
      ];
      order = config.agents.ruleOrder;
    };
  };
}
