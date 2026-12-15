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
    # Keep config.toml writable and the desktop client's preferences independent.
    extraArguments = "-c features.omit_skill_descriptions=false -c allow_login_shell=false";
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
