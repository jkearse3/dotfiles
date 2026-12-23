# Neovim: its Lua config, plugins, and startup check.
{
  # Its config runs fish from the home profile, which the shell feature
  # installs, and the jj, jjx, git, and lazygit that the vcs feature installs.
  requires = [
    "shell"
    "vcs"
  ];
  homeManager = ./home-manager.nix;
  checks = ./checks.nix;
}
