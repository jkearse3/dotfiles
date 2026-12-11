# Hex, the macOS voice-to-text app, from its Homebrew cask, with its settings
# and vocabulary.
{
  requires = [ "homebrew" ];
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
