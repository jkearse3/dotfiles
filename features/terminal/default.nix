# The terminal: Ghostty, its JetBrains Mono Nerd Font, and tmux.
{
  # tmux starts fish, which the shell feature installs, in each new pane.
  requires = [
    "homebrew"
    "shell"
  ];
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
