{
  nixConfig = {
    extra-substituters = [
      "https://cache.numtide.com"
    ];
    extra-trusted-public-keys = [
      "niks3.numtide.com-1:DTx8wZduET09hRmMtKdQDxNNthLQETkc/yaX7M4qK0g="
    ];
  };

  inputs = {
    nixpkgs-unstable.url = "github:NixOS/nixpkgs/nixos-unstable";

    home-manager-unstable = {
      url = "github:nix-community/home-manager/master";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    darwin = {
      url = "github:nix-darwin/nix-darwin/master";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    flake-parts.url = "github:hercules-ci/flake-parts";

    rust-overlay = {
      url = "github:oxalica/rust-overlay";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    # llm-agents keeps its own nixpkgs pin, which cache.numtide.com builds
    # against. Following ours yields the same store paths only while the two
    # pins happen to agree; once they diverge, the cache misses and the agent
    # packages build locally.
    llm-agents = {
      url = "github:numtide/llm-agents.nix";
    };

    nix-index-database = {
      url = "github:nix-community/nix-index-database";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    treefmt-nix = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    # Renders Mermaid flowcharts and sequence diagrams as terminal text, which
    # needs no image support from the terminal.
    mermaid-ascii = {
      url = "github:AlexanderGrooff/mermaid-ascii";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
      # The package never reads `alex`, the author's personal flake collection,
      # so it follows an input already locked instead of pinning its own tree.
      inputs.alex.follows = "nixpkgs-unstable";
    };

    dotfiles-private.url = "git+ssh://git@github.com/jkearse3/dotfiles-private";
  };

  outputs =
    inputs@{
      flake-parts,
      ...
    }:
    flake-parts.lib.mkFlake
      {
        inherit inputs;
      }
      {
        imports = [
          inputs.treefmt-nix.flakeModule

          ./flake/apps.nix
          ./flake/blueprints
          ./flake/checks.nix
          ./flake/devshell.nix
          ./flake/features.nix
          ./flake/nixpkgs.nix
          ./flake/packages.nix
          ./flake/python.nix
          ./flake/repo-files.nix
          ./flake/treefmt.nix
        ];

        systems = [
          "aarch64-darwin"
        ];
      };
}
