{ pkgs, ... }:
{
  # Upstream adds " 2" for coexistence with v1. nix-darwin copies the linked
  # bundle into /Applications/Nix Apps without changing its signed contents.
  environment.systemPackages = [
    (pkgs.linkFarm "opencode-desktop" {
      "Applications/OpenCode.app" = "${pkgs.llm-agents.opencode2-desktop}/Applications/OpenCode 2.app";
    })
  ];
}
