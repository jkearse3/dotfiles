{ pkgs, ... }:
{
  home.packages = [
    pkgs.repo.commit-message
  ];
}
