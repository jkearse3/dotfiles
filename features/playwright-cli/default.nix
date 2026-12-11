# playwright-cli, which drives a local browser from the terminal, and the agent
# skill that teaches agents to use it.
{
  # The skill is registered through the agents feature's skill options.
  requires = [ "agents" ];
  homeManager = ./home-manager.nix;
}
