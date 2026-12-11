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

  # Features a blueprint may select, from `flake/features.nix`.
  featureNames = lib.attrNames config.dotfiles.features;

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
        default = { };
        description = "Blueprint-specific Home Manager settings beyond its features";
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
        default = { };
        description = "Blueprint-specific nix-darwin settings beyond its features";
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
      features = mkOption {
        type = types.listOf (types.enum featureNames);
        default = [ ];
        description = ''
          Features under `features/` that this blueprint applies, by name, each
          at most once. Each contributes its Home Manager and nix-darwin halves,
          whichever it has; they apply in name order, whatever order this list
          gives.
        '';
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

  # The requirements that `selected`, a blueprint's feature names, leaves
  # unmet, as `{ feature, required }` pairs, given the `features` definitions.
  missingRequirements =
    features: selected:
    lib.concatMap (
      feature:
      map (required: { inherit feature required; }) (
        lib.filter (required: !lib.elem required selected) features.${feature}.requires
      )
    ) selected;

  # The names `selected` lists more than once.
  duplicateFeatures =
    selected: lib.filter (name: lib.count (other: other == name) selected > 1) (lib.unique selected);

  # `blueprint`'s features in name order, once it lists none twice and every
  # feature it selects has what it requires. Applying them in name order, not
  # the order the blueprint lists them, means reordering the list cannot change
  # a configuration; a feature whose definitions must come first, such as a PATH
  # entry, says so itself with `lib.mkBefore`.
  checkedFeatures =
    blueprintId: blueprint:
    let
      duplicates = duplicateFeatures blueprint.features;
      missing = missingRequirements config.dotfiles.features blueprint.features;
      errors =
        map (name: "blueprint `${blueprintId}` lists `${name}` more than once in `features`") duplicates
        ++ map (
          { feature, required }:
          "blueprint `${blueprintId}` selects `${feature}`, which requires `${required}`; add it to `features`"
        ) missing;
    in
    if errors == [ ] then
      lib.sort lib.lessThan blueprint.features
    else
      throw (lib.concatStringsSep "\n" errors);

  # `name` and every feature it requires, directly or through another, each
  # once; a cycle of requirements ends where it meets a feature already listed.
  requiresClosure =
    name:
    map (entry: entry.key) (
      builtins.genericClosure {
        startSet = [ { key = name; } ];
        operator = entry: map (key: { inherit key; }) config.dotfiles.features.${entry.key}.requires;
      }
    );

  # A stand-in blueprint for the `feature-<name>` checks that selects `features`
  # and adds `homeModule` and `darwinModule`. Its identity and state versions
  # are those of the first declared blueprint; nothing about them is
  # feature-specific.
  isolationSpec =
    {
      system,
      name,
      features,
      homeModule ? { },
      darwinModule ? { },
    }:
    let
      reference = lib.head (lib.attrValues config.dotfiles.blueprintDeclarations);
    in
    {
      blueprintId = "feature-${name}";
      inherit system features;
      inherit (reference) user;
      home = {
        inherit (reference.home) stateVersion;
        module = homeModule;
      };
      darwin = {
        inherit (reference.darwin) stateVersion;
        module = darwinModule;
      };
    };

  # A module declaring, for each feature in `absent` whose name is not already
  # an option namespace in `builtinOptions`, a stand-in option under that name.
  # Features declare their options under their own name, so reading or setting
  # it means `feature` depends on that absent feature; the stand-in fails saying
  # so, where the module system would fail with an attribute error that names
  # neither feature.
  absentFeatureOptions =
    feature: builtinOptions: absent:
    let
      fix = absentFeature: "add \"${absentFeature}\" to `requires` in features/${feature}/default.nix";
      standIn =
        absentFeature:
        lib.mkOption {
          type = lib.mkOptionType {
            name = "absent-feature";
            merge =
              loc: _:
              throw "feature `${feature}` sets options under `${lib.showOption loc}`, which feature `${absentFeature}` declares, but `${feature}` does not require it; ${fix absentFeature}.";
          };
          default = throw "feature `${feature}` reads options under `${absentFeature}`, which feature `${absentFeature}` declares, but `${feature}` does not require it; ${fix absentFeature}.";
          internal = true;
          visible = false;
        };
    in
    {
      options = lib.genAttrs (lib.filter (
        absentFeature: !(builtinOptions ? ${absentFeature})
      ) absent) standIn;
    };

  # `value` once `configuration`, evaluated with `features` and stand-ins for
  # the `absent` ones, passes the `feature-<name>` checks: its features declare
  # options only under their own names, and every stand-in a feature sets has
  # been merged, which fails naming the feature. No other module reads an absent
  # feature's options, so a definition would otherwise pass unnoticed.
  # `builtinOptions` are the options of a configuration without features.
  checkedPath =
    {
      features,
      absent,
      builtinOptions,
    }:
    configuration: value:
    let
      # A stand-in's own default has priority 1500 (`mkOptionDefault`); any
      # definition has less.
      setStandIns = lib.filter (
        absentFeature:
        !(builtinOptions ? ${absentFeature}) && configuration.options.${absentFeature}.highestPrio < 1500
      ) absent;
      errors = strayNamespaceErrors { inherit features absent builtinOptions; } configuration;
    in
    if errors != [ ] then
      throw (lib.concatStringsSep "\n" errors)
    else
      builtins.deepSeq (map (absentFeature: configuration.config.${absentFeature}) setStandIns) value;

  # One message for each top-level option namespace that `configuration` adds
  # beyond `builtinOptions`, other than the names of its `features` and the
  # stand-ins for the `absent` ones, naming the feature that declares it. Each
  # such namespace must be a selected feature's name, or the stand-ins could
  # not find a feature that reads it.
  strayNamespaceErrors =
    {
      features,
      absent,
      builtinOptions,
    }:
    configuration:
    let
      strayNamespaces = lib.subtractLists (features ++ absent) (
        lib.subtractLists (lib.attrNames builtinOptions) (lib.attrNames configuration.options)
      );
      # The feature directory that declares the options under `namespace`,
      # from the declaration's file.
      declaringFeature =
        namespace:
        let
          declarations = lib.concatMap (option: option.declarations) (
            lib.collect lib.isOption configuration.options.${namespace}
          );
          matches = lib.concatMap (
            file: lib.defaultTo [ ] (builtins.match ".*/features/([^/]+)/.*" (toString file))
          ) declarations;
        in
        if matches == [ ] then "one of ${lib.concatStringsSep ", " features}" else lib.head matches;
      strayNamespaceError =
        namespace:
        let
          feature = declaringFeature namespace;
        in
        "feature `${feature}` declares options under `${namespace}`; a feature declares options only under its own name, `${feature}.*`, so other features' checks can tell when they read them without requiring it.";
    in
    map strayNamespaceError strayNamespaces;

  blueprintOutputSpecs = lib.mapAttrs (blueprintId: blueprint: {
    inherit blueprintId;
    inherit (blueprint)
      system
      user
      home
      darwin
      ;
    features = checkedFeatures blueprintId blueprint;
    os = "darwin";
    homeConfigurationName = "${blueprint.user.name}@${blueprintId}";
    darwinConfigurationName = blueprintId;
  }) config.dotfiles.blueprintDeclarations;

  # The selected features' `homeManager` or `darwin` module files, in name
  # order; a feature without that half contributes nothing.
  featureModules =
    half: blueprint:
    lib.concatMap (
      name:
      lib.optional (
        config.dotfiles.features.${name}.${half} != null
      ) config.dotfiles.features.${name}.${half}
    ) blueprint.features;

  # The module, imported by both builders, that gives every blueprint module
  # this flake's values as typed options.
  flakeValuesModule = import ./flake-values.nix {
    inherit (config.dotfiles) repoFiles;
  };

  mkHomeConfiguration = import ./home-configuration.nix {
    inherit flakeValuesModule inputs withSystem;
    featureModules = featureModules "homeManager";
  };
  mkDarwinConfiguration = import ./darwin-configuration.nix {
    inherit flakeValuesModule inputs withSystem;
    featureModules = featureModules "darwin";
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

        # One `feature-<name>` check per feature: it evaluates the feature's
        # Home Manager and nix-darwin configurations with only the features it
        # requires, so a feature that depends on another without requiring it
        # fails here, even when every blueprint happens to select both. Every
        # other feature's option namespace is a stand-in that fails naming the
        # missing requirement. Any other thrown error, such as a module system
        # type error, is preceded by a trace saying which feature was checked and
        # how; `tryEval` cannot catch other errors, such as a missing attribute,
        # which fail without it. It evaluates without building, as
        # eval-blueprints does.
        noFeatures = isolationSpec {
          inherit system;
          name = "none";
          features = [ ];
        };
        builtinHomeOptions = (mkHomeConfiguration noFeatures).options;
        builtinDarwinOptions = (mkDarwinConfiguration noFeatures).options;

        isolationChecks = lib.mapAttrs' (
          name: _:
          let
            features = lib.sort lib.lessThan (requiresClosure name);
            absent = lib.subtractLists features (lib.attrNames config.dotfiles.features);
            spec = isolationSpec {
              inherit system name features;
              homeModule = absentFeatureOptions name builtinHomeOptions absent;
              darwinModule = absentFeatureOptions name builtinDarwinOptions absent;
            };
            hasHalf = half: lib.any (feature: config.dotfiles.features.${feature}.${half} != null) features;
            homeConfiguration = mkHomeConfiguration spec;
            darwinConfiguration = mkDarwinConfiguration spec;
            derivationPaths =
              lib.optional (hasHalf "homeManager") (
                checkedPath {
                  inherit features absent;
                  builtinOptions = builtinHomeOptions;
                } homeConfiguration homeConfiguration.activationPackage.drvPath
              )
              ++ lib.optional (hasHalf "darwin") (
                checkedPath {
                  inherit features absent;
                  builtinOptions = builtinDarwinOptions;
                } darwinConfiguration darwinConfiguration.system.drvPath
              );
            evaluated = builtins.tryEval (builtins.deepSeq derivationPaths derivationPaths);
            checked =
              if evaluated.success then
                derivationPaths
              else
                builtins.trace "The error below comes from the feature-${name} check, which evaluates feature `${name}` with only the features it requires (${if features == [ name ] then "none" else lib.concatStringsSep ", " (lib.remove name features)}). If `${name}` relies on another feature, add that feature to `requires` in features/${name}/default.nix." derivationPaths;
          in
          lib.nameValuePair "feature-${name}" (
            pkgs.writeText "feature-${name}" (
              builtins.unsafeDiscardStringContext (lib.concatStringsSep "\n" checked)
            )
          )
        ) config.dotfiles.features;
      in
      {
        packages.eval-blueprints = pkgs.writeText "eval-blueprints.json" (
          builtins.toJSON blueprintDerivationPaths
        );

        # Tests, on fixed features, how unmet feature requirements and features
        # listed twice are found, and how the `feature-<name>` checks find a
        # feature that reads or sets an absent feature's options or declares
        # options outside its own name.
        checks = isolationChecks // {
          feature-requirements =
            let
              features = {
                agents.requires = [
                  "secrets"
                  "nono"
                ];
                secrets.requires = [ ];
                nono.requires = [ ];
              };

              # Feature `x`'s `module`, evaluated as a `feature-x` check would,
              # beside feature `y`, which declares `y.enable`, or `y`'s stand-in
              # when `isYAbsent`.
              fixtureBuiltinOptions = (lib.evalModules { modules = [ ]; }).options;
              isolationFixture =
                { module, isYAbsent }:
                let
                  absent = lib.optional isYAbsent "y";
                  isolation = {
                    features = [ "x" ] ++ lib.optional (!isYAbsent) "y";
                    inherit absent;
                    builtinOptions = fixtureBuiltinOptions;
                  };
                  configuration = lib.evalModules {
                    modules = [
                      module
                      { options.x.enable = lib.mkOption { default = false; }; }
                      (
                        if isYAbsent then
                          absentFeatureOptions "x" fixtureBuiltinOptions absent
                        else
                          { options.y.enable = lib.mkOption { default = false; }; }
                      )
                    ];
                  };
                in
                {
                  # Whether the check passes, which `tryEval` can tell only
                  # because each failure it tests is a `throw`.
                  passes =
                    (builtins.tryEval (
                      checkedPath isolation configuration (builtins.deepSeq configuration.config "checked")
                    )).success;
                  strayNamespaceErrors = strayNamespaceErrors isolation configuration;
                };
              readsY = {
                module = { config, ... }: { x.enable = config.y.enable; };
              };
              setsY = {
                module.y.enable = true;
              };

              failures = lib.runTests {
                testAllMet = {
                  expr = missingRequirements features [
                    "agents"
                    "nono"
                    "secrets"
                  ];
                  expected = [ ];
                };
                testOneMissing = {
                  expr = missingRequirements features [
                    "agents"
                    "nono"
                  ];
                  expected = [
                    {
                      feature = "agents";
                      required = "secrets";
                    }
                  ];
                };
                testUnselectedFeatureIgnored = {
                  expr = missingRequirements features [ "nono" ];
                  expected = [ ];
                };
                testDuplicateFound = {
                  expr = duplicateFeatures [
                    "nono"
                    "agents"
                    "nono"
                  ];
                  expected = [ "nono" ];
                };
                testNoDuplicates = {
                  expr = duplicateFeatures [
                    "agents"
                    "nono"
                  ];
                  expected = [ ];
                };
                testReadOfAbsentFeatureFails = {
                  expr = (isolationFixture (readsY // { isYAbsent = true; })).passes;
                  expected = false;
                };
                testReadOfRequiredFeaturePasses = {
                  expr = (isolationFixture (readsY // { isYAbsent = false; })).passes;
                  expected = true;
                };
                testSetOfAbsentFeatureFails = {
                  expr = (isolationFixture (setsY // { isYAbsent = true; })).passes;
                  expected = false;
                };
                testSetOfRequiredFeaturePasses = {
                  expr = (isolationFixture (setsY // { isYAbsent = false; })).passes;
                  expected = true;
                };
                testStrayNamespaceNamed = {
                  expr =
                    (isolationFixture {
                      module = {
                        _file = "/fixture/features/x/home-manager.nix";
                        options.notes.enable = lib.mkOption { default = false; };
                      };
                      isYAbsent = true;
                    }).strayNamespaceErrors;
                  expected = [
                    "feature `x` declares options under `notes`; a feature declares options only under its own name, `x.*`, so other features' checks can tell when they read them without requiring it."
                  ];
                };
                testStrayNamespaceFails = {
                  expr =
                    (isolationFixture {
                      module.options.notes.enable = lib.mkOption { default = false; };
                      isYAbsent = false;
                    }).passes;
                  expected = false;
                };
              };
            in
            assert lib.assertMsg (
              failures == [ ]
            ) "feature-requirements tests failed: ${builtins.toJSON failures}";
            pkgs.writeText "feature-requirements" "";
        };
      };
  };
}
