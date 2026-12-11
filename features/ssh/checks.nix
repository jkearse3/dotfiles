# The ssh feature's checks, which `flake/features.nix` registers as
# `ssh-<name>`.
{ pkgs, ... }:
{
  # The home build runs this git key handle migration's fixture test, but
  # `nix flake check` does not build a home configuration.
  migrate-git-key-handle-name = pkgs.callPackage ./migrate-git-key-handle-name/package.nix { };
}
