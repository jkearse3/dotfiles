# The secrets feature's checks, which `flake/features.nix` registers as
# `secrets-<name>`.
{ pkgs, dotfiles }:
{
  # Pure tests of the manifest policy against fixtures and the repository's
  # manifest.
  manifest-policy = pkgs.callPackage ./lib/check.nix {
    repositoryManifest = dotfiles.repoFiles.secretspec;
  };
}
