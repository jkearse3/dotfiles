# Wires `blueprints/` into the flake: defines the blueprint declaration
# interface, imports the authored declarations, and turns each declaration into
# Home Manager, nix-darwin, and selector-inventory flake outputs.
{
  config,
  inputs,
  lib,
  withSystem,
  ...
}:
let
  inherit (lib) mkOption types;

  userDeclarationType = types.submodule {
    options = {
      name = mkOption {
        type = types.str;
        description = "User account name";
      };
      homeDirectory = mkOption {
        type = types.strMatching "^/.*";
        description = "Absolute user home directory";
      };
      runtimeDirectoryParent = mkOption {
        type = types.str;
        default = "/var/run/user";
        readOnly = true;
        description = ''
          Directory holding per-user runtime directories, each named after the
          account's uid on the machine, which is looked up when used because it
          differs between machines. macOS empties /var/run at every boot.
        '';
      };
    };
  };

  homeDeclarationType = types.submodule {
    options = {
      stateVersion = mkOption {
        type = types.str;
        description = "Home Manager state version";
      };
      module = mkOption {
        type = types.deferredModule;
        description = "Unevaluated Home Manager composition selected by this blueprint";
      };
    };
  };

  darwinDeclarationType = types.submodule {
    options = {
      stateVersion = mkOption {
        type = types.ints.unsigned;
        description = "nix-darwin state version";
      };
      module = mkOption {
        type = types.deferredModule;
        description = "Unevaluated nix-darwin composition selected by this blueprint";
      };
    };
  };

  blueprintDeclarationType = types.submodule {
    options = {
      system = mkOption {
        type = types.enum [ "aarch64-darwin" ];
        description = "Nix platform supported by this blueprint";
      };
      user = mkOption {
        type = userDeclarationType;
        description = "Primary user identity";
      };
      home = mkOption {
        type = homeDeclarationType;
        description = "Home Manager configuration";
      };
      darwin = mkOption {
        type = darwinDeclarationType;
        description = "nix-darwin configuration";
      };
    };
  };

  validateBlueprintDeclarations =
    blueprintDeclarations:
    let
      invalidIds = lib.filter (blueprintId: builtins.match "^[a-z0-9][a-z0-9-]*$" blueprintId == null) (
        builtins.attrNames blueprintDeclarations
      );
    in
    if blueprintDeclarations == { } then
      throw "At least one dotfiles.blueprintDeclarations entry is required"
    else if invalidIds == [ ] then
      blueprintDeclarations
    else
      throw "Invalid blueprint IDs: ${lib.concatStringsSep ", " invalidIds}";

  blueprintOutputSpecs = lib.mapAttrs (blueprintId: blueprint: {
    inherit blueprintId;
    inherit (blueprint)
      system
      user
      home
      darwin
      ;
    os = "darwin";
    homeConfigurationName = "${blueprint.user.name}@${blueprintId}";
    darwinConfigurationName = blueprintId;
  }) config.dotfiles.blueprintDeclarations;

  # The module, imported by both builders, that gives every blueprint module
  # this flake's values as typed options.
  flakeValuesModule = ./flake-values.nix;

  mkHomeConfiguration = import ./home-configuration.nix {
    inherit flakeValuesModule inputs withSystem;
  };
  mkDarwinConfiguration = import ./darwin-configuration.nix {
    inherit flakeValuesModule inputs withSystem;
  };
in
{
  options = {
    # Authored declarations are internal inputs; `flake.blueprints` below is
    # the smaller public inventory used to select the resulting outputs.
    dotfiles.blueprintDeclarations = mkOption {
      type = types.attrsOf blueprintDeclarationType;
      default = { };
      apply = validateBlueprintDeclarations;
      description = "Complete Home Manager and nix-darwin configuration recipes";
    };

    flake = {
      homeConfigurations = mkOption {
        type = types.lazyAttrsOf types.raw;
        default = { };
        description = "Home Manager configurations by user@blueprint ID";
      };
      darwinConfigurations = mkOption {
        type = types.lazyAttrsOf types.raw;
        default = { };
        description = "Darwin configurations by blueprint ID";
      };
      blueprints = mkOption {
        type = types.attrsOf types.raw;
        default = { };
        description = "Blueprint metadata used to select canonical flake outputs";
      };
    };
  };

  config = {
    # The authored declarations are a plain function of the flake inputs, so
    # this module is their only flake-parts entry point.
    dotfiles.blueprintDeclarations = import ../../blueprints { inherit inputs; };

    flake = {
      homeConfigurations = lib.mapAttrs' (
        _: blueprint: lib.nameValuePair blueprint.homeConfigurationName (mkHomeConfiguration blueprint)
      ) blueprintOutputSpecs;

      darwinConfigurations = lib.mapAttrs' (
        _: blueprint: lib.nameValuePair blueprint.darwinConfigurationName (mkDarwinConfiguration blueprint)
      ) blueprintOutputSpecs;

      blueprints = lib.mapAttrs (_: blueprint: {
        inherit (blueprint)
          darwinConfigurationName
          homeConfigurationName
          os
          system
          ;
        username = blueprint.user.name;
      }) blueprintOutputSpecs;
    };

    # `eval-blueprints` evaluates every blueprint of this system without
    # building any configuration: its content records the derivation paths of
    # each blueprint's Home Manager activation package and nix-darwin system,
    # and discarding their string context keeps those derivations out of its
    # inputs. Building it fails when either configuration fails to evaluate.
    # The flake outputs are only read by attribute here, so the configurations,
    # which take these packages through `pkgs.repo`, do not form a cycle
    # with it.
    perSystem =
      { pkgs, system, ... }:
      let
        blueprintDerivationPaths = lib.mapAttrs (_: blueprint: {
          home =
            builtins.unsafeDiscardStringContext
              config.flake.homeConfigurations.${blueprint.homeConfigurationName}.activationPackage.drvPath;
          darwin =
            builtins.unsafeDiscardStringContext
              config.flake.darwinConfigurations.${blueprint.darwinConfigurationName}.system.drvPath;
        }) (lib.filterAttrs (_: blueprint: blueprint.system == system) config.flake.blueprints);
      in
      {
        packages.eval-blueprints = pkgs.writeText "eval-blueprints.json" (
          builtins.toJSON blueprintDerivationPaths
        );
      };
  };
}
