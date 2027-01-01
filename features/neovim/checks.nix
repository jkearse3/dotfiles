# The neovim feature's checks, which `flake/features.nix` registers as
# `neovim-<name>`.
{ pkgs, ... }:
{
  # Runs the Neovim configuration's plenary specs on the plugin derivations
  # Home Manager installs (`plugins.nix`).
  lua-specs = pkgs.callPackage ./nvim/tests/check.nix { inherit (pkgs.repo) jj-ensure; };
}
