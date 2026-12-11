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

    # Not following our nixpkgs keeps cache.numtide.com hits.
    llm-agents.url = "github:numtide/llm-agents.nix";

    nix-index-database = {
      url = "github:nix-community/nix-index-database";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    treefmt-nix = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
    };

    mermaid-ascii = {
      url = "github:AlexanderGrooff/mermaid-ascii";
      inputs.nixpkgs.follows = "nixpkgs-unstable";
      # mermaid-ascii never reads `alex`; this avoids locking it.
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
