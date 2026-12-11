# Rex: the terminal multiplexer app from the rex-app Homebrew cask, and its
# configuration.
{
  # Rex launches fish from the home profile, where the shell feature installs it.
  requires = [
    "homebrew"
    "shell"
  ];
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
