# The coding agents: Claude Code, Codex, OpenCode, and pi, their launchers, sandbox,
# shared rules and skills, and the shell setup agents run with.
{
  # The launchers wrap each agent in nono's sandbox and resolve its secrets,
  # and the shared rules promise the tools that languages, nix, shell, and vcs
  # install.
  requires = [
    "languages"
    "nix"
    "nono"
    "secrets"
    "shell"
    "vcs"
  ];
  homeManager = ./home-manager.nix;
  checks = ./checks.nix;
  darwin = ./darwin.nix;
}
