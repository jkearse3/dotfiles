{
  agentInteractivePolicy,
  agentLauncher,
  config,
  lib,
  mcpConfigs,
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
  codexCommand = import ./command.nix { inherit pkgs; };
  codexLaunchers = mkAgentLaunchers {
    name = "codex";
    command = codexCommand "direct";
    nonoCommand = codexCommand "nono";
    secretEnvironment = null;
  };
in
{
  imports = [ ../rules.nix ];

  home.packages = [
    codexLaunchers.launcher
    codexLaunchers.nonoLauncher
  ];

  programs.codex = {
    enable = true;
    package = null; # Keep the direct and sandboxed launchers on PATH.

    # Codex writes trust decisions here. Switches reapply declared values
    # and leave retired servers in place until removed with codex mcp remove.
    mutableSettings = true;
    settings = mcpConfigs.codex // {
      features.omit_skill_descriptions = false;
      allow_login_shell = false;
      approval_policy = "on-request";
      approvals_reviewer = "auto_review";
      sandbox_mode = "workspace-write";
      tui.status_line = [
        "current-dir"
        "thread-name"
        "weekly-limit"
        "model-with-reasoning"
        "context-used"
        "used-tokens"
        "total-input-tokens"
        "total-output-tokens"
      ];
      tui.status_line_use_colors = true;
    };

    # Codex discovers the shared ~/.agents/skills tree directly.
    context = renderAgentsMarkdown {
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
