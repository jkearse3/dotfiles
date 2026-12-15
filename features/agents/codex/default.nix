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
  codexCommand =
    mode:
    lib.getExe (
      pkgs.writeShellApplication {
        name = "codex-${mode}";
        text = ''
          mode=${mode}
          codex=${lib.getExe pkgs.llm-agents.codex}
          ${builtins.readFile ./launch.sh}
        '';
      }
    );
  codexLaunchers = mkAgentLaunchers {
    name = "codex";
    command = codexCommand "direct";
    nonoCommand = codexCommand "nono";
    secretEnvironment = null;
  };
in
{
  imports = [
    ../rules.nix
    ./mcp.nix
  ];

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
