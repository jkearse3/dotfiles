# Registers the standalone tests and lint checks that `nix flake check` runs,
# and the `lint` package that builds only the lint checks.
#
# A test runs in the derivation that delivers what it tests, or, when nothing
# builds it, as a check registered explicitly here. Repository packages run
# their tests at build time, but the home build does not necessarily build
# every package, so they are registered here too.
#
# A linter run over repository files is defined here, with `mkLintCheck`
# unless it needs more than a read-only copy of them, as `lint-go` does. Any
# other check lives in its own `check.nix` next to its tests and is registered
# here with `callPackage`, as `flake/packages.nix` registers
# `packages/*/package.nix`.
#
# This file is a module function over the top-level flake-parts arguments, so
# a check can also read top-level flake outputs such as the home
# configurations.
{ config, lib, ... }:
let
  # The blueprint whose Home Manager configuration the `neovim-startup` check
  # starts Neovim from. It does not read the private flake input.
  neovimStartupBlueprint = config.flake.blueprints.laptop-dev-default;
  neovimStartupHomeConfig =
    config.flake.homeConfigurations.${neovimStartupBlueprint.homeConfigurationName}.config;
  # A home configuration whose Secure Enclave key handle path
  # `bootstrap/git-key.sh` must install to; every blueprint shares the path.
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

        # golangci-lint type-checks the module, so it runs over a writable
        # copy of the worktrees package's source with the dependencies the
        # package vendors; the package's `.golangci.yml` selects the linters.
        lint-go =
          let
            inherit (config.packages) worktrees;
          in
          pkgs.runCommand "lint-go"
            {
              nativeBuildInputs = [
                pkgs.go
                pkgs.golangci-lint
              ];
            }
            ''
              export HOME="$TMPDIR/home"
              export XDG_CACHE_HOME="$TMPDIR/xdg/cache"
              export GOCACHE="$TMPDIR/go/cache"
              export GOPATH="$TMPDIR/go/path"
              export GOLANGCI_LINT_CACHE="$TMPDIR/golangci-lint"
              export GOFLAGS=-mod=vendor
              export GOTOOLCHAIN=local

              cp -r ${worktrees.src} module
              chmod -R u+w module
              cp -r ${worktrees.goModules} module/vendor
              cd module
              echo "Linting Go..."
              golangci-lint run ./...

              touch "$out"
            '';
      };
    in
    {
      # Builds every lint check, the pi extension checks, and the herdr-app mods,
      # whose build checks them, so `nix build .#lint` runs all lint without
      # the slower tests.
      packages.lint = pkgs.linkFarm "lint" (
        lintChecks
        // {
          inherit (config.packages) herdr-app-mods pi-extensions-checked;
        }
      );

      # treefmt-nix contributes the `treefmt` check; the module system merges it
      # with these.
      checks =
        config.packages
        // lintChecks
        // {
          # Runs `bootstrap/git_key.py` against stand-ins for macOS's `sc_auth`
          # and `ssh-keygen`.
          git-key-bootstrap = pkgs.callPackage ../bootstrap/check.nix {
            handleRelative = lib.removePrefix "${gitKeyHomeConfig.home.homeDirectory}/" gitKeyHomeConfig.dotfiles.gitKey.handle;
          };

          # Runs the `nix` wrapper that snapshots jj against stub jj and Nix,
          # built with the same nixpkgs as the wrapper the home profile installs.
          nix-jj-snapshot-behavior = pkgs.callPackage ../packages/nix-jj-snapshot/check.nix { };

          diff-review-eval-boundary = pkgs.callPackage ../packages/diff-review-eval/boundary-check.nix { };

          manifest-policy = pkgs.callPackage ../modules/home/secrets/tests/check.nix { };
          secret-wrappers = pkgs.callPackage ../modules/home/secrets/tests/check.nix {
            test = "secret-wrappers";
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

          # The deploy tree copies `mod-lib/names.ts` into mods, and the home
          # build runs no test of it.
          herdr-app-names = pkgs.callPackage ../modules/home/terminal/herdr-app/names-check.nix { };

          # The home build runs no test of the mod-lib files the desk-spaces
          # sidebar draws its tree with.
          herdr-app-mod-lib = pkgs.callPackage ../modules/home/terminal/herdr-app/mod-lib-check.nix {
            herdrAppMods = config.packages.herdr-app-mods;
          };

          # The home build runs no test of the find mod's pure files.
          herdr-app-find = pkgs.callPackage ../modules/home/terminal/herdr-app/find-check.nix {
            herdrAppMods = config.packages.herdr-app-mods;
          };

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
