# Rex: the terminal multiplexer app from the rex-app Homebrew cask, and its
# configuration.
{
  requires = [ "homebrew" ];
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
