{
  dotfilesPackages,
  ...
}:
{
  imports = [
    ./ghostty
    ./resterm
    ./rex
    ./tmux
  ];

  agents.extraSkills.agent-terminals = ./agent-terminals;

  # Opens reusable jj worktrees as Rex sessions.
  home.packages = [ dotfilesPackages.worktrees ];

  # A short name for typing worktrees by hand. Scripts call worktrees itself,
  # since aliases exist only in interactive shells.
  programs = {
    fish.shellAliases.wts = "worktrees";
    zsh.shellAliases.wts = "worktrees";
  };
}
