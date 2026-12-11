# The coding agents: Claude Code, OpenCode, and pi, their launchers, sandbox,
# shared rules and skills, and the shell setup agents run with.
{
  # The launchers wrap each agent in nono's sandbox and resolve its secrets,
  # and the shared rules promise the tools that nix, shell, vcs, and yaml
  # install.
  requires = [
    "nix"
    "nono"
    "secrets"
    "shell"
    "vcs"
    "yaml"
  ];
  homeManager = ./home-manager.nix;
}
