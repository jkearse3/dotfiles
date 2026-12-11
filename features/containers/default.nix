# Containers and Kubernetes: Docker Desktop from its Homebrew cask, and the
# command-line tools that work with it.
{
  requires = [ "homebrew" ];
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
