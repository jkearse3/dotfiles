# The neovim feature's checks, which `flake/features.nix` registers as
# `neovim-<name>`.
{ pkgs, ... }:
{
  # The home build runs this Neovim site migration's fixture test, but
  # `nix flake check` does not build a home configuration.
  migrate-neovim-site = pkgs.callPackage ./migrate-neovim-site/package.nix { };

  # Runs the Neovim configuration's plenary specs on the plugin derivations
  # Home Manager installs (`plugins.nix`).
  lua-specs = pkgs.callPackage ./nvim/tests/check.nix { inherit (pkgs.repo) jjx; };
}
