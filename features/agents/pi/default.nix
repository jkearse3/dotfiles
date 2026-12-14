{
  agentInteractivePolicy,
  agentLauncher,
  mcpConfigs,
  config,
  pkgs,
  lib,
  ...
}:
let
  renderAgentsMarkdown = import ../renderAgentsMarkdown.nix { inherit lib; };

  mkAgentLaunchers = import ../mkAgentLaunchers.nix {
    inherit
      agentInteractivePolicy
      agentLauncher
      lib
      pkgs
      ;
    # From the nono feature, which the agents feature requires.
    mkNonoWrapper = config.nono.mkWrapper;
    # From the secrets feature, which the agents feature requires.
    mkSecretsWrapper = config.secrets.mkWrapper;
  };

  # The `pi` secret environment supplies EXA_API_KEY. It is optional: when
  # absent, the MCP extension omits the header.
  piLaunchers = mkAgentLaunchers {
    name = "pi";
    command = lib.getExe pkgs.llm-agents.pi;
    secretEnvironment = "pi";
  };
in
{
  imports = [
    ../rules.nix
    ../skills.nix
  ];

  config = {
    # Home Manager merges these keys into the writable settings file on every
    # switch, so a declared value replaces whatever Pi wrote. Pi keeps every
    # undeclared key, including the `packages` entries `pi install` writes.
    # Removing a key here leaves its last value in the file until it is edited
    # by hand.
    programs.pi-coding-agent = {
      enable = true;

      # `pi` and `nono-pi` below are the only Pi executables on PATH.
      package = null;

      mutableSettings = true;
      settings = {
        defaultProvider = "openai";
        defaultModel = "gpt-6.2-sol";
        theme = "tokyonight";

        # Suppresses the changelog screen. Pi stamps this key only when it is
        # unset or the changelog holds newer entries, so a version above every
        # release is never rewritten.
        lastChangelogVersion = "999.999.999";

        # Without it pi runs `/bin/bash`, which is bash 3.2 on macOS.
        shellPath = config.agents.shellPath;
      };
    };

    home = {
      packages = [
        piLaunchers.launcher
        piLaunchers.nonoLauncher
      ];

      file = {
        ".pi/agent/AGENTS.md".text = renderAgentsMarkdown {
          title = "Pi Instructions";
          registries = [
            {
              name = "shared";
              sources = config.agents.rules;
            }
          ];
          order = config.agents.ruleOrder;
        };

        # Pi auto-discovers `<dir>/index.ts` under its standard global directory,
        # so a new extension needs no registration. The directory is an
        # immutable store tree with lockfile-derived runtime dependencies,
        # built only after the extensions type-check, so extension changes
        # reach Pi at the next switch.
        ".pi/agent/extensions".source = pkgs.repo.pi-extension-root.override {
          mcpServers = mcpConfigs.pi;
        };
        ".pi/agent/skills" = {
          source = config.agents.skillsDir;
          recursive = true;
        };
        ".pi/agent/themes/tokyonight.json".source = ./themes/tokyonight.json;
      };
    };
  };
}
