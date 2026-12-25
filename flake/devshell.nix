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
          # Editors' Pyrefly resolves the same third-party imports with it as the
          # lint check.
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
        shellHook = ''
          piRepoRoot="$(${pkgs.git}/bin/git rev-parse --show-toplevel 2>/dev/null || true)"
          if [ -z "$piRepoRoot" ]; then
            echo "devshell: pi extension types not linked; not inside a git worktree" >&2
          elif [ ! -d "$piRepoRoot/features/agents/pi/extensions" ]; then
            echo "devshell: pi extension types not linked; $piRepoRoot/features/agents/pi/extensions is missing" >&2
          else
            piExtensionTypes="$piRepoRoot/features/agents/pi/extensions/.pi-types"
            if [ -d "$piExtensionTypes" ] && [ ! -L "$piExtensionTypes" ]; then
              rm -rf "$piExtensionTypes"
            fi
            ln -sfn ${config.packages.pi-extension-types} "$piExtensionTypes"
            unset piExtensionTypes
          fi
          unset piRepoRoot
        '';
      };
    };
}
