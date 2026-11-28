{
  ...
}:
{
  imports = [
    ./ghostty
    ./herdr-app
    ./resterm
    ./rex
    ./tmux
  ];

  # How an agent inside a terminal multiplexer runs jobs, servers, and other
  # agents in terminals the user can watch, as a shared rule in the agent
  # instruction files this repo renders. It states outcomes, the user's limits,
  # and facts shared by both multiplexers, and leaves the commands to each
  # multiplexer's own guide and rule.
  agents.sharedRules.agent-terminals = ./agent-terminals.md;
}
