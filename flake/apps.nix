# Registers the flake apps that build and switch the selected blueprint, update
# dependencies, count the tokens of or print its agent rules, and compare what
# every blueprint installs with a base revision:
# `nix run .#<app> --
# [options]` from the repository root.
# Each app runs the `dotfiles-apps` script (`packages/dotfiles-apps`) with its
# own name as the command. The script is a flake check rather than a package,
# so `nix flake check` runs its shellcheck. `dotfiles-apps-arguments` tests its
# argument and blueprint-selection errors, the switch apps' refusal to run from
# a linked Git worktree, and the arguments package-update passes to the package
# updaters, using real Git repositories. `dotfiles-apps-flake-update` tests how
# flake-update checks, resumes, and describes an update, using stub `nix`
# commands and a real jj repository. It also checks that the output lines the
# flake-update skill quotes still appear. `dotfiles-apps-rules-tokens` tests how
# rules-tokens resolves a base revision and counts and compares the rules, using
# a stub `nix` and real jj and Git repositories, and what rules-print prints.
# `dotfiles-apps-blueprint-diff` tests what blueprint-diff evaluates, builds,
# and reports, using a stub `nix` and a real jj repository.
{
  config,
  lib,
  ...
}:
let
  blueprintIds = builtins.attrNames config.flake.blueprints;
  testedBlueprintId = builtins.head blueprintIds;
  testedBlueprintSystem = config.flake.blueprints.${testedBlueprintId}.system;
in
{
  perSystem =
    {
      pkgs,
      self',
      ...
    }:
    let
      dotfilesApps = pkgs.callPackage ../packages/dotfiles-apps/package.nix {
        inherit (self'.packages) commit-message token-count;
        inherit (config.flake) blueprints;
      };

      mkDotfilesApp = command: description: {
        program = pkgs.writeShellScriptBin command ''
          exec ${lib.getExe dotfilesApps} ${command} "$@"
        '';
        meta.description = description;
      };
    in
    {
      apps = {
        build-home = mkDotfilesApp "build-home" "Build the selected blueprint's Home Manager configuration and diff it";
        switch-home = mkDotfilesApp "switch-home" "Build and activate the selected blueprint's Home Manager configuration";
        build-system = mkDotfilesApp "build-system" "Build the selected blueprint's nix-darwin configuration and diff it";
        switch-system = mkDotfilesApp "switch-system" "Build and activate the selected blueprint's nix-darwin configuration";
        package-update = mkDotfilesApp "package-update" "Pin every package with an updater to its latest upstream release";
        flake-update = mkDotfilesApp "flake-update" "Update flake inputs and package pins, check the flake, build the selected blueprint's configurations, and commit with jj";
        rules-tokens = mkDotfilesApp "rules-tokens" "Count the tokens of the selected blueprint's agent rules, per rule, optionally against a base revision";
        rules-print = mkDotfilesApp "rules-print" "Print the selected blueprint's rendered agent rules file";
        blueprint-diff = mkDotfilesApp "blueprint-diff" "Compare what every blueprint installs at a base revision and in the working tree";
      };

      checks = {
        dotfiles-apps = dotfilesApps;
        dotfiles-apps-arguments =
          pkgs.runCommand "dotfiles-apps-arguments" { nativeBuildInputs = [ pkgs.git ]; }
            ''
              bash ${../packages/dotfiles-apps/arguments-test.sh} ${lib.getExe dotfilesApps} ${lib.escapeShellArg (builtins.head blueprintIds)}
              touch "$out"
            '';
        dotfiles-apps-flake-update =
          pkgs.runCommand "dotfiles-apps-flake-update"
            {
              nativeBuildInputs = [
                pkgs.git
                pkgs.jujutsu
              ];
            }
            ''
              bash ${../packages/dotfiles-apps/flake-update-test.sh} ${lib.getExe dotfilesApps} ${
                lib.escapeShellArgs [
                  testedBlueprintId
                  testedBlueprintSystem
                  (lib.systems.elaborate testedBlueprintSystem).rust.rustcTarget
                ]
              } ${../packages/dotfiles-apps/skills/flake-update/SKILL.md}
              touch "$out"
            '';
        dotfiles-apps-blueprint-diff =
          pkgs.runCommand "dotfiles-apps-blueprint-diff"
            {
              nativeBuildInputs = [
                pkgs.git
                pkgs.jq
                pkgs.jujutsu
              ];
            }
            ''
              bash ${../packages/dotfiles-apps/blueprint-diff-test.sh} ${lib.getExe dotfilesApps} ${
                lib.escapeShellArgs [
                  testedBlueprintId
                  config.flake.blueprints.${testedBlueprintId}.homeConfigurationName
                  config.flake.blueprints.${testedBlueprintId}.darwinConfigurationName
                ]
              }
              touch "$out"
            '';
        dotfiles-apps-rules-tokens =
          pkgs.runCommand "dotfiles-apps-rules-tokens"
            {
              nativeBuildInputs = [
                pkgs.git
                pkgs.jq
                pkgs.jujutsu
              ];
            }
            ''
              bash ${../packages/dotfiles-apps/rules-tokens-test.sh} ${lib.getExe dotfilesApps} ${lib.escapeShellArg testedBlueprintId} ${lib.getExe self'.packages.token-count}
              touch "$out"
            '';
      };
    };
}
