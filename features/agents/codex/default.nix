{
  mkAgentLaunchers,
  config,
  mcpConfigs,
  pkgs,
  ...
}:
let
  codexCommand = import ./command.nix { inherit pkgs; };
  codexLaunchers = mkAgentLaunchers {
    name = "codex";
    command = codexCommand "direct";
    nonoCommand = codexCommand "nono";
    # Only Codex needs its sessions and file-backed credentials.
    nonoAllow = [ "${config.home.homeDirectory}/.codex" ];
    secretEnvironment = null;
  };
in
{
  home.packages = [
    codexLaunchers.launcher
    codexLaunchers.nonoLauncher
  ];

  home.file.".codex/themes/tokyonight.tmTheme".source =
    pkgs.runCommandLocal "codex-tokyonight.tmTheme" { nativeBuildInputs = [ pkgs.python3 ]; }
      ''
        python3 ${./tokyonight.py} ${pkgs.repo.tokyonight} > "$out"
      '';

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
      tui = {
        theme = "tokyonight";
        status_line = [
          "current-dir"
          "thread-name"
          "weekly-limit"
          "model-with-reasoning"
          "context-used"
          "used-tokens"
          "total-input-tokens"
          "total-output-tokens"
        ];
        status_line_use_colors = true;
      };
    };

    # Codex discovers the shared ~/.agents/skills tree directly.
    context = config.agents.renderInstructions "Codex Instructions";
  };
}
