# The coding agents: Claude Code, OpenCode, and pi, their launchers, sandbox,
# shared rules and skills, and the shell setup agents run with.
{
  # The launchers wrap each agent in nono's sandbox and resolve its secrets.
  requires = [
    "nono"
    "secrets"
  ];
  homeManager = ./home-manager.nix;
}
