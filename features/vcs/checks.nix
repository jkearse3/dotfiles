# The vcs feature's checks, which `flake/features.nix` registers as
# `vcs-<name>`.
{ pkgs, ... }:
{
  # Runs the signing program git and jj use against a stand-in `ssh-keygen`.
  ssh-sign-with-secure-enclave = pkgs.callPackage ./ssh-sign-with-secure-enclave/check.nix { };
}
