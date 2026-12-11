# Registers the standalone tests and lint checks that `nix flake check` runs,
# and the `lint` package that builds only the lint checks.
#
# A test runs in the derivation that delivers what it tests, or, when nothing
# builds it, as a check registered explicitly here. Repository packages run
# their tests at build time, but the home build does not necessarily build
# every package, so they are registered here too.
#
# A linter run over repository files is defined here with `mkLintCheck`. Any
# other check lives in its own `check.nix` next to its tests and is registered
# here with `callPackage`, as `overlays/packages.nix` registers
# `packages/*/package.nix`.
#
# This file is a module function over the top-level flake-parts arguments, so
# a check can also read top-level flake outputs such as the home
# configurations.
{ config, lib, ... }:
let
  inherit (config.dotfiles) repoFiles;

  # The blueprint whose Home Manager configuration the `neovim-startup` check
  # starts Neovim from. It does not read the private flake input.
  neovimStartupBlueprint = config.flake.blueprints.laptop-dev-default;
  neovimStartupHomeConfig =
    config.flake.homeConfigurations.${neovimStartupBlueprint.homeConfigurationName}.config;
  # A home configuration whose Secure Enclave key handle paths
  # `bootstrap/secure-enclave-keys.sh` must install to; every blueprint shares
  # the paths.
  gitKeyHomeConfig =
    config.flake.homeConfigurations.${config.flake.blueprints.laptop-dev-default.homeConfigurationName}.config;
in
{
  perSystem =
    {
      config,
      pkgs,
      system,
      typeCheckingPython,
      ...
    }:
    let
      # Builds a check that runs `command`, a linter invocation, from the root
      # of a read-only copy of `fileset`, a subset of the repository, with
      # `tools` on PATH. The check fails when `command` fails. Only files in
      # the flake source are linted, so untracked files are not. HOME and the
      # XDG cache point into the build's temporary directory, so linters
      # cannot read user configuration.
      mkLintCheck =
        {
          name,
          fileset,
          tools,
          command,
        }:
        let
          src = lib.fileset.toSource {
            root = ../.;
            inherit fileset;
          };
        in
        pkgs.runCommand name
          {
            nativeBuildInputs = tools;
          }
          ''
            export HOME="$TMPDIR/home"
            export XDG_CACHE_HOME="$TMPDIR/xdg/cache"
            mkdir -p "$HOME" "$XDG_CACHE_HOME"

            cd ${src}
            ${command}

            touch "$out"
          '';

      # The linters, run over the files in the flake source. `packages.lint`
      # builds them together, and they are flake checks individually.
      lintChecks = {
        # A feature reads only files inside its own directory under
        # `features/`, so it reaches another feature only through `requires`
        # and options, and can change without breaking others. The ast-grep
        # rule in `flake/lint/features` finds every path that goes up a
        # directory, and `check-parent-paths.sh` fails those that leave the
        # feature; their header says what else Nix already refuses. The rule's
        # own tests run first.
        lint-features = mkLintCheck {
          name = "lint-features";
          fileset = lib.fileset.unions [
            ./lint/features
            (lib.fileset.fileFilter (file: file.hasExt "nix") ../features)
          ];
          tools = [
            pkgs.ast-grep
            pkgs.coreutils
            pkgs.jq
          ];
          command = ''
            echo "Checking that features read only their own files..."
            ast-grep test --config flake/lint/features/sgconfig.yml --skip-snapshot-tests
            ast-grep scan --config flake/lint/features/sgconfig.yml --filter feature-parent-path \
              --json=stream features | bash flake/lint/features/check-parent-paths.sh
          '';
        };

        lint-nix = mkLintCheck {
          name = "lint-nix";
          fileset = lib.fileset.fileFilter (file: file.hasExt "nix") ../.;
          tools = [
            pkgs.statix
            pkgs.deadnix
          ];
          command = ''
            echo "Linting Nix files..."
            statix check .
            deadnix --fail .
          '';
        };

        # `.shellcheckrc` enables `external-sources`, so the fileset also
        # carries every file a script sources, provided scripts source only other
        # `.sh` or `.bash` files.
        lint-shell = mkLintCheck {
          name = "lint-shell";
          fileset = lib.fileset.unions [
            ../.shellcheckrc
            (lib.fileset.fileFilter (file: file.hasExt "sh" || file.hasExt "bash") ../.)
          ];
          tools = [
            pkgs.findutils
            pkgs.shellcheck
          ];
          command = ''
            echo "Linting shell scripts..."
            find . -type f \( -name '*.sh' -o -name '*.bash' \) -print0 | sort -z | xargs -0 shellcheck
          '';
        };

        # `pyrefly.toml` selects the checked directories and import roots, so
        # the fileset carries every Python source and project file rather than
        # repeating those lists; Ruff lints every Python file in it.
        lint-python = mkLintCheck {
          name = "lint-python";
          fileset = lib.fileset.unions [
            ../pyrefly.toml
            ../ruff.toml
            (lib.fileset.fileFilter (
              file: file.hasExt "py" || file.hasExt "pyi" || file.name == "pyproject.toml"
            ) ../.)
          ];
          # Pyrefly queries the interpreter for the Python version and
          # platform; without one it falls back to defaults that report
          # different diagnostics than an editor or shell with Python does.
          # `typeCheckingPython` also carries the third-party imports of the
          # Python `pyrefly.toml` checks; the development shell puts the same
          # interpreter on PATH for editors.
          tools = [
            pkgs.pyrefly
            pkgs.ruff
            typeCheckingPython
          ];
          # The source copy is read-only, so Ruff keeps no cache.
          command = ''
            echo "Checking Python types..."
            pyrefly check --min-severity warn
            echo "Linting Python..."
            ruff check --no-cache
          '';
        };
      };
    in
    {
      # Builds every lint check and the pi extension checks, so `nix build .#lint`
      # runs all lint without the slower tests.
      packages.lint = pkgs.linkFarm "lint" (
        lintChecks
        // {
          inherit (config.packages) pi-extensions-checked;
        }
      );

      # treefmt-nix contributes the `treefmt` check; the module system merges it
      # with these.
      checks =
        config.packages
        // lintChecks
        // {
          # Runs `bootstrap/secure_enclave_keys.py` against stand-ins for macOS's
          # `sc_auth` and `ssh-keygen`.
          secure-enclave-keys-bootstrap = pkgs.callPackage ../bootstrap/check.nix {
            handleRelative = lib.removePrefix "${gitKeyHomeConfig.home.homeDirectory}/" gitKeyHomeConfig.dotfiles.gitKey.handle;
            hostsHandleRelative = lib.removePrefix "${gitKeyHomeConfig.home.homeDirectory}/" gitKeyHomeConfig.dotfiles.hostsKey.handle;
          };

          # Runs the `nix` wrapper that snapshots jj against stub jj and Nix,
          # built with the same nixpkgs as the wrapper the home profile installs.
          nix-jj-snapshot-behavior = pkgs.callPackage ../packages/nix-jj-snapshot/check.nix { };

          diff-review-eval-boundary = pkgs.callPackage ../packages/diff-review-eval/boundary-check.nix { };

          # Runs the secrets feature's wrappers, and the pi and opencode
          # launchers built on them, against a stand-in SecretSpec. It spans
          # features, so it is registered here rather than in either one.
          secret-wrappers = pkgs.callPackage ../features/secrets/lib/check.nix {
            test = "secret-wrappers";
            repositoryManifest = repoFiles.secretspec;
            consumerModules = {
              pi = ../modules/home/agents/pi/default.nix;
              opencode = ../modules/home/agents/opencode/default.nix;
            };
          };

          # The home build runs this jj config migration's fixture test, but
          # `nix flake check` does not build a home configuration.
          migrate-jj-signing-key =
            pkgs.callPackage ../modules/home/vcs/jj/migrate-jj-signing-key/package.nix
              { };

          # Runs the signing program git and jj use against a stand-in
          # `ssh-keygen`.
          ssh-sign-with-secure-enclave =
            pkgs.callPackage ../modules/home/vcs/ssh-sign-with-secure-enclave/check.nix
              { };

          # The home build runs this jj config migration's fixture test, but
          # `nix flake check` does not build a home configuration.
          migrate-jj-sign-on-push =
            pkgs.callPackage ../modules/home/vcs/jj/migrate-jj-sign-on-push/package.nix
              { };

          # The home build runs this Neovim site migration's fixture test, but
          # `nix flake check` does not build a home configuration.
          migrate-neovim-site = pkgs.callPackage ../modules/home/neovim/migrate-neovim-site/package.nix { };

          # The home build runs this git key handle migration's fixture test,
          # but `nix flake check` does not build a home configuration.
          migrate-git-key-handle-name =
            pkgs.callPackage ../modules/home/ssh/migrate-git-key-handle-name/package.nix
              { };

          # Runs the Neovim configuration's plenary specs on the plugin
          # derivations Home Manager installs (`modules/home/neovim/plugins.nix`).
          neovim = pkgs.callPackage ../modules/home/neovim/nvim/tests/check.nix {
            inherit (config.packages) jjx;
          };
        }
        # Starts Neovim as Home Manager installs it for the blueprint, so the
        # check exists only on that blueprint's system.
        // lib.optionalAttrs (system == neovimStartupBlueprint.system) {
          neovim-startup = pkgs.callPackage ../modules/home/neovim/startup-check.nix {
            neovim = neovimStartupHomeConfig.programs.neovim.finalPackage;
            neovimConfig = neovimStartupHomeConfig.home.file.".config/nvim".source;
            neovimPack = neovimStartupHomeConfig.xdg.dataFile."nvim/site/pack/hm".source;
          };
        };
    };
}
