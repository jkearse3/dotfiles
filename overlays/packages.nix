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
      go-jj-checkout = final.callPackage ../packages/go-jj-checkout/package.nix {
        inherit go-git go-jj mkGoLibrary;
      };
      go-jj = final.callPackage ../packages/go-jj/package.nix {
        inherit go-git go-realpath mkGoLibrary;
      };
      go-lsof = final.callPackage ../packages/go-lsof/package.nix {
        inherit go-realpath mkGoLibrary;
      };
      go-modules = final.callPackage ../packages/go-modules/package.nix { };
      go-realpath = final.callPackage ../packages/go-realpath/package.nix { inherit mkGoLibrary; };
      go-shell = final.callPackage ../packages/go-shell/package.nix { inherit mkGoLibrary; };
      jj-ensure = final.callPackage ../packages/jj-ensure/package.nix {
        inherit
          go-git
          go-jj
          go-jj-checkout
          mkGoCli
          ;
      };
      jj-backup = final.callPackage ../packages/jj-backup/package.nix { inherit go-git go-jj mkGoCli; };
      jj-land = final.callPackage ../packages/jj-land/package.nix { inherit go-git go-jj mkGoCli; };
      jj-pull = final.callPackage ../packages/jj-pull/package.nix {
        inherit go-git go-jj mkGoCli;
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
      playwright-cli = final.callPackage ../packages/playwright-cli/package.nix { };
      ports = final.callPackage ../packages/ports/package.nix { };
      run-isolated = final.callPackage ../packages/run-isolated/package.nix {
        inherit go-realpath mkGoCli;
        nono = final.nono-without-tests;
      };
      scratch-sweep = final.callPackage ../packages/scratch-sweep/package.nix {
        inherit go-lsof go-realpath mkGoCli;
      };
      token-count = final.callPackage ../packages/token-count/package.nix { inherit mkGoCli; };
      tokyonight = final.callPackage ../packages/tokyonight/package.nix { };
      worktree-include = final.callPackage ../packages/worktree-include/package.nix {
        inherit go-git mkGoCli;
      };
      worktrees = final.callPackage ../packages/worktrees/package.nix {
        inherit
          codex-worktree
          direnv-worktree
          go-fzf
          go-git
          go-jj
          go-jj-checkout
          go-lsof
          go-realpath
          go-shell
          mkGoCli
          worktree-include
          ;
      };
    };

    llm-agents = llmAgents // {
      # OpenCode 2 installed as `bin/opencode` wrapping `bin/.opencode-wrapped`,
      # the layout of the OpenCode 1 package, so the program and its process
      # keep the names tools already know. Upstream installs it as `opencode2`
      # to coexist with v1. The version check uses `meta.mainProgram`, but the
      # auto-update check reads the wrapper at a hard-coded path.
      opencode = llmAgents.opencode2.overrideAttrs (
        old:
        let
          renameWrapper = builtins.replaceStrings [ "$out/bin/opencode2" ] [ "$out/bin/opencode" ];
        in
        {
          installPhase = renameWrapper old.installPhase;
          postInstallCheck = renameWrapper old.postInstallCheck;
          postFixup =
            builtins.replaceStrings [ "/bin/.opencode2-wrapped" ] [ "/bin/.opencode-wrapped" ]
              old.postFixup;
          meta = old.meta // {
            mainProgram = "opencode";
          };
        }
      );
    };

    mermaid-ascii = inputs.mermaid-ascii.packages.${system};
  };

  clashes = builtins.filter (name: prev ? ${name}) (builtins.attrNames sets);
in
if clashes == [ ] then
  sets
else
  throw "overlays/packages.nix: nixpkgs already defines ${builtins.concatStringsSep ", " clashes}; rename the package set"
