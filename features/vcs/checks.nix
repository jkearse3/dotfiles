# The vcs feature's checks, which `flake/features.nix` registers as
# `vcs-<name>`.
{ pkgs, ... }:
{
  # The home build runs this jj config migration's fixture test, but
  # `nix flake check` does not build a home configuration.
  migrate-jj-signing-key = pkgs.callPackage ./jj/migrate-jj-signing-key/package.nix { };

  # Runs the signing program git and jj use against a stand-in `ssh-keygen`.
  ssh-sign-with-secure-enclave = pkgs.callPackage ./ssh-sign-with-secure-enclave/check.nix { };
}
