# Exports the repository packages, which `overlays/packages.nix` adds to the
# nixpkgs set that `flake/nixpkgs.nix` constructs, as the flake's packages.
{
  perSystem =
    { pkgs, ... }:
    {
      # The repository's packages, which `overlays/packages.nix` builds into
      # `pkgs.repo` so the configurations install the same derivations.
      packages = pkgs.repo;
    };
}
