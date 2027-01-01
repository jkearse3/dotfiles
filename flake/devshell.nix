{
  perSystem =
    {
      config,
      pkgs,
      ...
    }:
    {
      devShells.default = pkgs.mkShell {
        packages = [
          config.treefmt.build.wrapper
          config.packages.codex-worktree
          config.packages.commit-message
          config.packages.direnv-worktree
          config.packages.jj-ensure
          config.packages.worktree-include

          pkgs.bash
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
      };
    };
}
