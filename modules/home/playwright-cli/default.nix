{ pkgs, ... }:
{
  imports = [ ../agents/skills.nix ];

  home.packages = [ pkgs.repo.playwright-cli ];
  agents.extraSkills."playwright-cli" = ./skill;
}
