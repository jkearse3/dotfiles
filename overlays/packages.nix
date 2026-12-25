# Adds the packages the configurations install from outside nixpkgs, one set
# per flake that builds them, so a package's name says where it comes from and
# no nixpkgs name changes meaning:
# - `pkgs.repo`: the packages built from this repository's `packages/`;
# - `pkgs.llm-agents`: the llm-agents flake's coding-agent packages, which keep
#   that flake's own nixpkgs pin;
# - `pkgs.mermaid-ascii`: the mermaid-ascii flake's packages.
# Evaluation fails when nixpkgs itself defines one of these names.
{ inputs }:
final: prev:
let
  inherit (final.stdenv.hostPlatform) system;

  # The pi module delivers this directory to pi; the packages below build its
  # npm dependencies, check its sources, and assemble its extension root.
  piExtensions = ../features/agents/pi/extensions;

  llmAgents = inputs.llm-agents.packages.${system};

  # Build the Go packages in `packages/<name>/`: a library or a CLI. They are
  # functions, not packages, so they stay out of the sets below and recipes
  # receive them by name.
  mkGoLibrary = final.callPackage ../lib/mk-go-library.nix {
    inherit (final.repo) go-modules;
  };
  mkGoCli = final.callPackage ../lib/mk-go-cli.nix {
    inherit mkGoLibrary;
    inherit (final.repo) go-cli;
  };

  sets = {
    # `rec` lets package recipes explicitly inject sibling repository packages.
    repo = rec {
      agent-store = final.callPackage ../packages/agent-store/package.nix {
        inherit go-git mkGoCli;
      };
      agent-interactive-denied = final.callPackage ../packages/agent-interactive-denied/package.nix { };
      codex-worktree = final.callPackage ../packages/codex-worktree/package.nix {
        inherit go-git mkGoCli;
      };
      commit-message = final.callPackage ../packages/commit-message/package.nix { inherit mkGoCli; };
      direnv-worktree = final.callPackage ../packages/direnv-worktree/package.nix {
        inherit go-git mkGoCli;
      };
      go-cli = final.callPackage ../packages/go-cli/package.nix { inherit mkGoLibrary; };
      go-fzf = final.callPackage ../packages/go-fzf/package.nix { inherit mkGoLibrary; };
      go-git = final.callPackage ../packages/go-git/package.nix { inherit mkGoLibrary; };
      go-jj = final.callPackage ../packages/go-jj/package.nix {
        inherit go-git go-realpath mkGoLibrary;
      };
      go-lsof = final.callPackage ../packages/go-lsof/package.nix {
        inherit go-realpath mkGoLibrary;
      };
      go-modules = final.callPackage ../packages/go-modules/package.nix { };
      go-realpath = final.callPackage ../packages/go-realpath/package.nix { inherit mkGoLibrary; };
      go-shell = final.callPackage ../packages/go-shell/package.nix { inherit mkGoLibrary; };
      jjx = final.callPackage ../packages/jjx/package.nix {
        inherit
          codex-worktree
          commit-message
          direnv-worktree
          go-fzf
          go-git
          go-jj
          go-realpath
          go-shell
          mkGoCli
          worktree-include
          ;
      };
      margin = final.callPackage ../packages/margin/package.nix {
        inherit
          agent-store
          go-fzf
          go-git
          go-realpath
          mkGoCli
          ;
      };
      nix-jj-snapshot = final.callPackage ../packages/nix-jj-snapshot/package.nix { };
      pi-extension-deps = final.callPackage ../packages/pi-extension-deps/package.nix {
        extensions = piExtensions;
      };
      # The types must come from the same pi the home modules install, so this
      # takes the llm-agents package rather than the nixpkgs pi-coding-agent.
      pi-extension-types = final.callPackage ../packages/pi-extension-types/package.nix {
        inherit (final.llm-agents) pi;
      };
      pi-extensions-checked = final.callPackage ../packages/pi-extensions-checked/package.nix {
        inherit (final.llm-agents) pi;
        inherit pi-extension-deps pi-extension-types;
        extensions = piExtensions;
      };
      pi-extension-root = final.callPackage ../packages/pi-extension-root/package.nix {
        inherit pi-extension-deps pi-extensions-checked;
        extensions = piExtensions;
      };
      playwright-cli = final.callPackage ../packages/playwright-cli/package.nix { };
      ports = final.callPackage ../packages/ports/package.nix { };
      scratch-sweep = final.callPackage ../packages/scratch-sweep/package.nix {
        inherit go-lsof go-realpath mkGoCli;
      };
      token-count = final.callPackage ../packages/token-count/package.nix { inherit mkGoCli; };
      worktree-include = final.callPackage ../packages/worktree-include/package.nix {
        inherit go-git mkGoCli;
      };
      worktrees = final.callPackage ../packages/worktrees/package.nix {
        inherit
          go-fzf
          go-git
          go-jj
          go-lsof
          go-realpath
          go-shell
          jjx
          mkGoCli
          ;
      };
    };

    llm-agents = llmAgents // {
      # OpenCode 2 installed as `bin/opencode` wrapping `bin/.opencode-wrapped`,
      # the layout of the OpenCode 1 package, so the program and its process
      # keep the names tools already know. Upstream installs it as `opencode2`
      # to coexist with v1. Upstream's install check runs `meta.mainProgram`, so
      # a rename that misses fails the build.
      opencode = llmAgents.opencode2.overrideAttrs (old: {
        installPhase =
          builtins.replaceStrings [ "$out/bin/opencode2" ] [ "$out/bin/opencode" ]
            old.installPhase;
        postFixup =
          builtins.replaceStrings [ "/bin/.opencode2-wrapped" ] [ "/bin/.opencode-wrapped" ]
            old.postFixup;
        meta = old.meta // {
          mainProgram = "opencode";
        };
      });
    };

    mermaid-ascii = inputs.mermaid-ascii.packages.${system};
  };

  clashes = builtins.filter (name: prev ? ${name}) (builtins.attrNames sets);
in
if clashes == [ ] then
  sets
else
  throw "overlays/packages.nix: nixpkgs already defines ${builtins.concatStringsSep ", " clashes}; rename the package set"
