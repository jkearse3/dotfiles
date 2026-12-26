# The shell: fish, zsh, and starship for the user, fish as the login shell,
# and the per-user runtime directory that XDG_RUNTIME_DIR points at.
{
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
  checks = ./checks.nix;
}
