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

  # When an agent inside a terminal multiplexer runs jobs, servers, and other
  # agents in terminals the user can watch, and the limits it keeps, as a shared
  # rule in the agent instruction files this repo renders. The rule has agents
  # load the agent-terminals skill before starting one; the skill holds the
  # conventions, shared facts, and a reference per multiplexer for the facts its
  # own guide leaves out or gets wrong.
  agents.sharedRules.agent-terminals = ./agent-terminals.md;
  agents.extraSkills.agent-terminals = ./agent-terminals;
}
