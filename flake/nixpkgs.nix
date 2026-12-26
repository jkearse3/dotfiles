# Constructs the one nixpkgs set, from `nixpkgs-unstable`, that the flake's own
# builds use: repository packages, apps, checks, formatters, the development
# shell, and the configurations. Packages taken from the `llm-agents` input keep
# that flake's own nixpkgs pin and do not get these overlays.
{
  inputs,
  ...
}:
{
  perSystem =
    {
      system,
      ...
    }:
    let
      pkgs = import inputs.nixpkgs-unstable {
        inherit system;
        config.allowUnfree = true;
        overlays = [
          (import inputs.rust-overlay)
          inputs.nix-index-database.overlays.nix-index
          (import ../overlays/moreutils.nix)
          (import ../overlays/nono.nix)
          (import ../overlays/packages.nix { inherit inputs; })
        ];
      };
    in
    {
      # flake-parts makes these arguments available to `perSystem` modules and,
      # through `withSystem`, to the configuration constructors. Setting `pkgs`
      # replaces flake-parts' default, which would import `inputs.nixpkgs`, so
      # treefmt-nix's formatters come from this set too.
      _module.args = {
        inherit pkgs;
      };
    };
}
