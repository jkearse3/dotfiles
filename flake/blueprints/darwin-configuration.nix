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
    darwinBaselineModule =
      {
        config,
        lib,
        options,
        ...
      }:
      let
        # The features whose files list Homebrew packages, named by their
        # directory under `features/`.
        homebrewFeatures = lib.unique (
          lib.concatMap
            (
              kind:
              lib.concatMap (
                file:
                let
                  match = builtins.match ".*/features/([^/]+)/.*" (toString file);
                in
                lib.optional (match != null) (lib.head match)
              ) options.homebrew.${kind}.files
            )
            [
              "taps"
              "brews"
              "casks"
            ]
        );
        listsPackages =
          config.homebrew.taps != [ ] || config.homebrew.brews != [ ] || config.homebrew.casks != [ ];
      in
      {
        nixpkgs.pkgs = pkgs;

        system.primaryUser = blueprint.user.name;
        system.stateVersion = blueprint.darwin.stateVersion;

        # nix-darwin ignores Homebrew packages while Homebrew is disabled, so a
        # feature listing casks without requiring `homebrew` would install
        # nothing and say nothing.
        assertions = [
          {
            assertion = !listsPackages || config.homebrew.enable;
            message = "Homebrew packages are listed but Homebrew is not enabled, so nix-darwin would ignore them; ${
              lib.concatMapStringsSep "; " (
                feature: "add \"homebrew\" to `requires` in features/${feature}/default.nix"
              ) homebrewFeatures
            }.";
          }
        ];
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
