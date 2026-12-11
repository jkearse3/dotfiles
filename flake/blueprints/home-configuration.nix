{
  featureModules,
  inputs,
  flakeValuesModule,
  withSystem,
}:
blueprint:
let
  home-manager = inputs.home-manager-unstable;
  homeManagerBaselineModule = {
    home = {
      username = blueprint.user.name;
      inherit (blueprint.user) homeDirectory;
      inherit (blueprint.home) stateVersion;
    };
    programs.home-manager.enable = true;
    xdg.enable = true;
    xdg.configFile."dotfiles/blueprint-id".text = "${blueprint.blueprintId}\n";
  };
in
withSystem blueprint.system (
  { pkgs, ... }:
  home-manager.lib.homeManagerConfiguration {
    inherit pkgs;
    modules = [
      homeManagerBaselineModule
      flakeValuesModule
      blueprint.home.module
    ]
    ++ featureModules blueprint;
    extraSpecialArgs = {
      dotfilesUser = blueprint.user;
    };
  }
)
