# Registers repository packages against the nixpkgs set that
# `flake/nixpkgs.nix` constructs.
{
  inputs,
  ...
}:
{
  perSystem =
    {
      pkgs,
      system,
      ...
    }:
    let
      # The pi module delivers this directory to pi; the packages below build its
      # npm dependencies, check its sources, and assemble its extension root.
      piExtensions = ../modules/home/agents/pi/extensions;

      # The personal herdr-app mods, the shared code they link to, and the
      # project config that type-checks them, laid out as in
      # `modules/home/terminal/herdr-app` so the mods' relative links to
      # `../../mod-lib` resolve.
      herdrAppModSources = pkgs.lib.fileset.toSource {
        root = ../modules/home/terminal/herdr-app;
        fileset = pkgs.lib.fileset.unions [
          ../modules/home/terminal/herdr-app/mods
          ../modules/home/terminal/herdr-app/mod-lib
          ../modules/home/terminal/herdr-app/tsconfig.json
        ];
      };
    in
    {
      # `rec` lets package recipes explicitly inject sibling repository packages
      # instead of discovering them through the eventual flake output.
      packages = rec {
        agent-store = pkgs.callPackage ../packages/agent-store/package.nix { };
        agent-interactive-denied = pkgs.callPackage ../packages/agent-interactive-denied/package.nix { };
        argparse-completions = pkgs.callPackage ../packages/argparse-completions/package.nix { };
        commit-message = pkgs.callPackage ../packages/commit-message/package.nix {
          inherit argparse-completions;
        };
        direnv-worktree = pkgs.callPackage ../packages/direnv-worktree/package.nix {
          inherit argparse-completions;
        };
        diff-review-eval = pkgs.callPackage ../packages/diff-review-eval/package.nix {
          inherit argparse-completions commit-message;
          revision = inputs.self.rev or inputs.self.dirtyRev or "unknown";
        };
        jjx = pkgs.callPackage ../packages/jjx/package.nix {
          inherit
            argparse-completions
            commit-message
            direnv-worktree
            worktree-include
            ;
        };
        herdr-app = inputs.llm-agents.packages.${system}.herdr-app;
        herdr-app-mod-types = pkgs.callPackage ../packages/herdr-app-mod-types/package.nix {
          inherit herdr-app;
        };
        herdr-app-mods = pkgs.callPackage ../packages/herdr-app-mods/package.nix {
          inherit herdr-app herdr-app-mod-types;
          nodejs = pkgs.nodejs_24;
          modSources = herdrAppModSources;
        };
        herdr-core = inputs.llm-agents.packages.${system}.herdr-core;
        herdr-jj-workspaces = pkgs.callPackage ../packages/herdr-jj-workspaces/package.nix {
          inherit
            argparse-completions
            herdr-app
            herdr-core
            jjx
            ;
        };
        nix-jj-snapshot = pkgs.callPackage ../packages/nix-jj-snapshot/package.nix { };
        pi-extension-deps = pkgs.callPackage ../packages/pi-extension-deps/package.nix {
          extensions = piExtensions;
        };
        # The types must come from the same pi the home modules install, so this
        # takes the llm-agents package rather than the nixpkgs pi-coding-agent.
        pi-extension-types = pkgs.callPackage ../packages/pi-extension-types/package.nix {
          inherit (inputs.llm-agents.packages.${system}) pi;
        };
        pi-extensions-checked = pkgs.callPackage ../packages/pi-extensions-checked/package.nix {
          inherit (inputs.llm-agents.packages.${system}) pi;
          inherit pi-extension-deps pi-extension-types;
          extensions = piExtensions;
        };
        pi-extension-root = pkgs.callPackage ../packages/pi-extension-root/package.nix {
          inherit pi-extension-deps pi-extensions-checked;
          extensions = piExtensions;
        };
        playwright-cli = pkgs.callPackage ../packages/playwright-cli/package.nix { };
        ports = pkgs.callPackage ../packages/ports/package.nix { };
        scratch-sweep = pkgs.callPackage ../packages/scratch-sweep/package.nix {
          inherit argparse-completions;
        };
        token-count = pkgs.callPackage ../packages/token-count/package.nix {
          inherit argparse-completions;
        };
        worktree-include = pkgs.callPackage ../packages/worktree-include/package.nix {
          inherit argparse-completions;
        };
        worktrees = pkgs.callPackage ../packages/worktrees/package.nix {
          inherit
            argparse-completions
            herdr-app
            herdr-core
            jjx
            ;
        };
      };
    };
}
