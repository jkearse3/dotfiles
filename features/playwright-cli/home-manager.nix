{ pkgs, ... }:
{
  home.packages = [ pkgs.repo.playwright-cli ];
  agents.extraSkills."playwright-cli" = ./skill;
}
