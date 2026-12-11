{
  featureModules,
  inputs,
  flakeValuesModule,
  withSystem,
}:
blueprint:
withSystem blueprint.system (
  { pkgs, ... }:
  let
    darwinBaselineModule = {
      nixpkgs.pkgs = pkgs;

      system.primaryUser = blueprint.user.name;
      system.stateVersion = blueprint.darwin.stateVersion;
    };
  in
  inputs.darwin.lib.darwinSystem {
    inherit (blueprint) system;
    modules = [
      darwinBaselineModule
      flakeValuesModule
      blueprint.darwin.module
    ]
    ++ featureModules blueprint;
  }
)
