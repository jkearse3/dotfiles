# Homebrew, which installs the Mac apps that features list as casks. A feature
# that sets `homebrew.casks` requires this one, since nix-darwin ignores casks
# while Homebrew is disabled.
{
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
