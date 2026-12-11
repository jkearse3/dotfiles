# Nix: the tools for writing and running it, the flake's binary cache for plain
# `nix` commands, and the jj-snapshot wrapper. Determinate Nix runs the daemon.
{
  homeManager = ./home-manager.nix;
  darwin = ./darwin.nix;
}
