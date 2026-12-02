{
  perSystem =
    {
      config,
      typeCheckingPython,
      pkgs,
      ...
    }:
    {
      devShells.default = pkgs.mkShell {
        packages = [
          # First, so its python3 comes before the plain one jjx and
          # commit-message bring onto PATH: editors' Pyrefly then resolves the
          # third-party imports the lint check does.
          typeCheckingPython

          config.treefmt.build.wrapper
          config.packages.commit-message
          config.packages.jjx

          pkgs.bash
          pkgs.pyrefly
          pkgs.coreutils
          pkgs.deadnix
          pkgs.git
          pkgs.gnugrep
          pkgs.gnused
          pkgs.go
          pkgs.golangci-lint
          pkgs.jq
          pkgs.jujutsu
          pkgs.nodejs
          pkgs.nvd
          pkgs.perl
          pkgs.secretspec
          pkgs.shellcheck
          pkgs.statix
          pkgs.typescript
        ];

        # Editors resolve pi's modules through this link, which the extensions'
        # `tsconfig.json` extends. It is per-checkout: work happens in worktrees
        # under ~/.worktrees, so a `home.file` entry would serve the main
        # checkout alone. Runtime npm dependencies remain an ordinary, gitignored
        # `node_modules`; this separate link cannot be confused with packages npm
        # owns. The link is replaced whenever the shell starts so a Pi version
        # bump cannot leave editors pinned to stale declarations.
        #
        # The herdr-app mods' `tsconfig.json` extends `.herdr-app-types` the same
        # way, linked per checkout for the same reason, and replaced on every
        # start so a herdr-app bump cannot leave editors on the old app's API.
        #
        # Python's setup hook exports PYTHONPATH with the site-packages of every
        # Python package above. Nothing here needs it: typeCheckingPython finds
        # its own modules, and jjx and commit-message are wrapped programs. Left
        # set, it adds the installed jjx and commit-message to the import path
        # editors' Pyrefly resolves, which the lint check does not see.
        shellHook = ''
          unset PYTHONPATH

          piRepoRoot="$(${pkgs.git}/bin/git rev-parse --show-toplevel 2>/dev/null || true)"
          if [ -z "$piRepoRoot" ]; then
            echo "devshell: pi extension types not linked; not inside a git worktree" >&2
          elif [ ! -d "$piRepoRoot/modules/home/agents/pi/extensions" ]; then
            echo "devshell: pi extension types not linked; $piRepoRoot/modules/home/agents/pi/extensions is missing" >&2
          else
            piExtensionTypes="$piRepoRoot/modules/home/agents/pi/extensions/.pi-types"
            if [ -d "$piExtensionTypes" ] && [ ! -L "$piExtensionTypes" ]; then
              rm -rf "$piExtensionTypes"
            fi
            ln -sfn ${config.packages.pi-extension-types} "$piExtensionTypes"
            unset piExtensionTypes
          fi
          unset piRepoRoot

          herdrAppRepoRoot="$(${pkgs.git}/bin/git rev-parse --show-toplevel 2>/dev/null || true)"
          if [ -z "$herdrAppRepoRoot" ]; then
            echo "devshell: herdr-app mod types not linked; not inside a git worktree" >&2
          elif [ ! -d "$herdrAppRepoRoot/modules/home/terminal/herdr-app" ]; then
            echo "devshell: herdr-app mod types not linked; $herdrAppRepoRoot/modules/home/terminal/herdr-app is missing" >&2
          else
            herdrAppModTypes="$herdrAppRepoRoot/modules/home/terminal/herdr-app/.herdr-app-types"
            if [ -d "$herdrAppModTypes" ] && [ ! -L "$herdrAppModTypes" ]; then
              rm -rf "$herdrAppModTypes"
            fi
            ln -sfn ${config.packages.herdr-app-mod-types} "$herdrAppModTypes"
            unset herdrAppModTypes
          fi
          unset herdrAppRepoRoot
        '';
      };
    };
}
