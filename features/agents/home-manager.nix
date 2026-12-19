{ lib, pkgs, ... }:
{
  imports = [
    ./launch
    ./rules.nix
    ./skills.nix
    ./shell.nix
    ./claude
    ./codex
    ./opencode
    ./pi
  ];

  _module.args.mcpConfigs = import ./mcp.nix { inherit lib; };

  home.packages = [
    pkgs.repo.agent-interactive-denied
    pkgs.repo.agent-store
    pkgs.repo.margin
    pkgs.repo.scratch-sweep
    pkgs.repo.token-count
  ];
}
