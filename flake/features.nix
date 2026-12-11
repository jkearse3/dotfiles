# The features blueprints select by name. Each is a directory
# `features/<name>/` whose `default.nix` is a manifest: which of its two module
# files exist and the features it requires, such as
# `{ requires = [ "homebrew" ]; homeManager = ./home-manager.nix; darwin = ./darwin.nix; }`.
# `home-manager.nix` is an ordinary Home Manager module and `darwin.nix` an
# ordinary nix-darwin module; a manifest holds no modules itself. Evaluation
# checks the manifest's shape, and every failure names the feature and the
# fix. A feature reads only files in its own directory (the lint-features
# check); its modules take packages from `pkgs` and other flake values from the
# `dotfiles.*` options of `flake/blueprints/flake-values.nix`.
{ config, lib, ... }:
let
  inherit (lib) mkOption types;

  # Every feature, wired explicitly: a feature directory missing here fails
  # evaluation below, and a file nothing imports has no effect.
  featureNames = [
    "agents"
    "apps"
    "bash"
    "build-deps"
    "containers"
    "database"
    "gcp"
    "go"
    "hex"
    "homebrew"
    "hunk"
    "javascript"
    "jsonnet"
    "kdl"
    "lua"
    "markdown"
    "media"
    "neovim"
    "nix"
    "nono"
    "playwright-cli"
    "protobuf"
    "python"
    "resterm"
    "rex"
    "rust"
    "secrets"
    "security"
    "shell"
    "ssh"
    "terminal"
    "toml"
    "vcs"
    "yaml"
    "zk"
  ];

  featureDirectories = lib.attrNames (
    lib.filterAttrs (_: type: type == "directory") (builtins.readDir ../features)
  );
  unlistedDirectories = lib.subtractLists featureNames featureDirectories;

  # The keys a manifest may set. `homeManager` and `darwin` name the half's
  # module file, and `checks` the file returning the feature's checks; each
  # has one fixed name.
  halfFiles = {
    homeManager = "home-manager.nix";
    darwin = "darwin.nix";
    checks = "checks.nix";
  };
  manifestKeys = lib.attrNames halfFiles ++ [ "requires" ];

  # The ways the manifest `manifest` of feature `name` breaks its shape, as
  # messages naming the fix.
  manifestErrors =
    name: manifest:
    let
      directory = ../features/${name};
      manifestFile = "features/${name}/default.nix";
      unknownKeys = lib.subtractLists manifestKeys (lib.attrNames manifest);
      unknownKeyError =
        key:
        "${manifestFile} sets `${key}`, which is not a manifest key; the keys are ${
          lib.concatMapStringsSep ", " (k: "`${k}`") manifestKeys
        }."
        + lib.optionalString (key == "home") (
          " Home Manager options such as `home.packages` go in features/${name}/home-manager.nix,"
          + " which the manifest names with `homeManager = ./home-manager.nix;`."
        );
      halfError =
        half: file:
        if manifest ? ${half} then
          lib.optional (manifest.${half} != directory + "/${file}")
            "${manifestFile}: `${half}` must be `./${file}`, the file holding the feature's ${
              if half == "checks" then "checks" else "module"
            }; a manifest does not hold ${if half == "checks" then "checks" else "modules"} itself."
        else
          lib.optional (builtins.pathExists (directory + "/${file}"))
            "features/${name}/${file} exists, but ${manifestFile} does not set `${half} = ./${file};`, so it would have no effect.";
    in
    if !builtins.isAttrs manifest then
      [
        "${manifestFile} must be an attribute set, a manifest such as `{ homeManager = ./home-manager.nix; }`."
      ]
    else
      map unknownKeyError unknownKeys ++ lib.concatLists (lib.mapAttrsToList halfError halfFiles);

  manifests = lib.genAttrs featureNames (name: import ../features/${name});
  allManifestErrors = lib.concatLists (lib.mapAttrsToList manifestErrors manifests);

  # A feature as blueprints read it; `manifestErrors` has already checked the
  # shape, so these types only document it.
  featureType = types.submodule {
    options = {
      homeManager = mkOption {
        type = types.nullOr types.path;
        default = null;
        description = "The feature's Home Manager module file, `./home-manager.nix`, if it has one";
      };
      darwin = mkOption {
        type = types.nullOr types.path;
        default = null;
        description = "The feature's nix-darwin module file, `./darwin.nix`, if it has one";
      };
      checks = mkOption {
        type = types.nullOr types.path;
        default = null;
        description = ''
          The feature's checks file, `./checks.nix`, if it has one: a function of
          `{ pkgs, dotfiles }`, where `dotfiles` holds `repoFiles`, returning
          checks by name.
        '';
      };
      requires = mkOption {
        type = types.listOf (types.enum featureNames);
        default = [ ];
        description = ''
          Features this one depends on, such as one whose options its modules
          read. A blueprint that selects this feature must select them too.
        '';
      };
    };
  };
in
{
  options.dotfiles.features = mkOption {
    type = types.attrsOf featureType;
    readOnly = true;
    description = "Features by name, from `features/<name>/default.nix`";
  };

  config = {
    dotfiles.features =
      if unlistedDirectories != [ ] then
        throw "Feature directories not wired in flake/features.nix: ${
          lib.concatMapStringsSep ", " (directory: "features/${directory}") unlistedDirectories
        }"
      else if allManifestErrors != [ ] then
        throw (lib.concatStringsSep "\n" allManifestErrors)
      else
        manifests;

    # Evaluates every feature, so one no blueprint selects still fails on a
    # manifest error or an unknown requirement.
    perSystem =
      { pkgs, ... }:
      {
        checks = {
          features = pkgs.writeText "features.json" (
            builtins.toJSON (
              lib.mapAttrs (_: feature: { inherit (feature) requires; }) config.dotfiles.features
            )
          );
        }
        # Each feature's own checks, named `<feature>-<check>`.
        // lib.concatMapAttrs (
          name: feature:
          lib.optionalAttrs (feature.checks != null) (
            lib.mapAttrs' (check: lib.nameValuePair "${name}-${check}") (
              import feature.checks {
                inherit pkgs;
                dotfiles = { inherit (config.dotfiles) repoFiles; };
              }
            )
          )
        ) config.dotfiles.features;
      };
  };
}
