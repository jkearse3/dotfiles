# Neovim: its Lua config, plugins, startup check, and the migration of its
# old site directory.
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
