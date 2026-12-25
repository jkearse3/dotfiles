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
          config.packages.commit-message
          config.packages.jjx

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
