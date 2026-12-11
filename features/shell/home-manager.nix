{
  imports = [
    ./fish.nix
    ./starship.nix
    ./tools.nix
    ./zsh.nix
    (import ./runtime-directory.nix).homeManager
  ];
}
