# Claude Code asset delivery: the wrapper, the settings, and the files rendered
# into `~/.claude`. Settings reach Claude Code in two layers: `policySettings`
# as a launch flag, and `programs.claude-code.settings` merged into the
# writable `~/.claude/settings.json` at each switch.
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

  configDir = "${config.home.homeDirectory}/.claude";

  # The settings no machine may change: what Claude Code may do without
  # asking, and that it adds no attribution. The launchers pass this file with
  # `--settings`, which Claude Code resolves above user, project, and
  # project-local settings, so `~/.claude/settings.json`, which is writable
  # from inside the `coding-agents` sandbox, cannot take
  # `permissions.defaultMode` or `attribution` over.
  #
  # Arrays union across layers. A lower layer can therefore add to `allow`,
  # `deny`, and `ask` but never remove a rule pinned here, and a pinned `deny`
  # or `ask` beats an `allow` from below. That is also how a repository's own
  # `.claude/settings.json` adds rules, and how a user-scope "always allow"
  # grant takes effect. The other additive channels in the user file, such as
  # `hooks`, `env`, and `statusLine`, stay open to a sandboxed write; that
  # residue is accepted.
  #
  # The `claude-settings-precedence` check in `../checks.nix` asks the packaged
  # binary whether precedence and array union still hold, since Claude Code
  # documents neither. It does not exercise how competing rules resolve when a
  # tool runs.
  policySettings = ./settings.json;

  # `Read` and `Edit` rule contents are the only ones Claude Code resolves as
  # paths, and a lone leading slash anchors them at the directory holding the
  # settings file they came from, which for the policy is a Nix store
  # directory. The `//`, `~/`, and bare-relative forms anchor elsewhere.
  storeAnchoredRules = lib.filter (rule: builtins.match "(Read|Edit)\\(/([^/].*)?\\)" rule != null) (
    lib.concatMap (behavior: (lib.importJSON policySettings).permissions.${behavior} or [ ]) [
      "allow"
      "deny"
      "ask"
    ]
  );

  # Mods are Claude Code plugins built from function hooks. The launchers name
  # this folder in CLAUDE_CODE_PLUGIN_DIRS, and Claude Code loads each child
  # folder holding `.claude-plugin/plugin.json`. The installed folder is a
  # read-only store copy, so a mod edit reaches it only at the next switch.
  # Setting CLAUDE_MODS_DIR to a checkout's `mods` folder loads that folder's
  # mods instead, so a session hot-reloads a mod as it is saved and Claude Code
  # can write its `.claude-plugin/types/` declarations there.
  modsPath = "${configDir}/mods";
  mcpManifest = pkgs.writeText "plugin.json" (builtins.toJSON mcpConfigs.claude);
  mods = pkgs.runCommandLocal "claude-mods" { } ''
    mkdir -p "$out/dotfiles-mcp/.claude-plugin"
    cp -R ${./mods}/. "$out/"
    cp ${mcpManifest} "$out/dotfiles-mcp/.claude-plugin/plugin.json"
  '';

  claude-wrapped = pkgs.symlinkJoin {
    name = "claude-code-wrapped";
    paths = [
      pkgs.llm-agents.claude-code
    ];
    buildInputs = [
      pkgs.makeWrapper
    ];
    postBuild = ''
      # `CLAUDE_CODE_SHELL` pins the Bash tool's shell; without it Claude Code
      # detects one from `$SHELL`, and fish is not a shell it accepts.
      wrapProgram $out/bin/claude \
        --set CLAUDE_CODE_DISABLE_BACKGROUND_TASKS 1 \
        --set CLAUDE_CODE_SHELL ${config.agents.shellPath} \
        --set CLAUDE_CONFIG_DIR ${configDir}
    '';
  };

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

  claudeLaunchers = mkAgentLaunchers {
    name = "claude";
    command = "${claude-wrapped}/bin/claude";
    secretEnvironment = null;
    setup = ''
      if [ -n "''${CLAUDE_MODS_DIR-}" ] && [ ! -d "$CLAUDE_MODS_DIR" ]; then
        echo "claude: CLAUDE_MODS_DIR is not a directory: $CLAUDE_MODS_DIR" >&2
        exit 1
      fi

      # Assigned rather than appended to. CLAUDE_MODS_DIR stands in for the
      # installed mods, so a checkout's copy of a mod never loads beside the
      # installed copy of the same plugin, and a claude started inside a
      # session, which inherits this variable, does not load either set twice.
      # A caller adds a folder of its own with `--plugin-dir`.
      export CLAUDE_CODE_PLUGIN_DIRS="''${CLAUDE_MODS_DIR:-${modsPath}}"
    '';
    # `--settings` precedes "$@", and a later occurrence displaces an earlier
    # one, so an explicit flag from the caller still wins.
    extraArguments = "--settings ${policySettings}";
    extraTmpdirVariables = [ "CLAUDE_CODE_TMPDIR" ];
  };
in
{
  imports = [
    ../skills.nix
    ../rules.nix
    ../shell.nix
  ];

  assertions = [
    {
      assertion = storeAnchoredRules == [ ];
      message = "claude settings.json permission rules would anchor under the Nix store; use `//`, `~/`, or a working-directory-relative path: ${lib.concatStringsSep ", " storeAnchoredRules}";
    }
  ];

  programs.claude-code = {
    enable = true;
    package = null; # Keep the direct and sandboxed launchers on PATH.
    inherit configDir;

    # Claude Code writes `/config` changes and user-scope permission grants to
    # `settings.json`. Each switch reapplies the values declared here and
    # leaves every other key as the machine has it, so a declared preference
    # changed at runtime lasts until the next switch.
    #
    # `permissions` never belongs here: the merge replaces arrays, which would
    # drop the machine's grants. `model` and `modelSettings` are left to the
    # machine so a `/model` choice survives a switch.
    mutableSettings = true;
    settings = {
      agentPushNotifEnabled = true;
      autoCompactWindow = 400000;
      autoMemoryEnabled = false;
      disableAgentView = true;
      editorMode = "vim";
      idleCompaction = false;
      outputStyle = "Concise";
      promptSuggestionEnabled = false;
      skipAutoPermissionPrompt = true;
      # Claude Code runs this in a shell at each update, with the session as
      # JSON on stdin, and draws what it prints under the prompt.
      statusLine = {
        type = "command";
        command = "${lib.getExe pkgs.jq} -r -f ${./statusline.jq}";
      };
      theme = "dark-ansi";
      tui = "fullscreen";
      verbose = false;
    };
  };

  home.packages = [
    claudeLaunchers.launcher
    claudeLaunchers.nonoLauncher
    pkgs.llm-agents.ccusage
    (pkgs.writeShellScriptBin "claude-mcp-add-linear" ''
      exec claude mcp add linear-server -s local --transport http https://mcp.linear.app/mcp
    '')
  ];
  home.file = {
    # Claude's native binary mode checks for ~/.local/bin/claude on startup.
    # Since auto-update is disabled via llm-agents.nix wrapper, this path is unused.
    # Symlink to suppress the warning. It points at the launch wrapper rather
    # than the inner binary so that anything that does reach it still carries
    # the policy settings.
    ".local/bin/claude".source = "${claudeLaunchers.launcher}/bin/claude";

    ".claude/skills" = {
      source = config.agents.skillsDir;
      recursive = true;
    };
    ".claude/mods".source = mods;
    ".claude/CLAUDE.md".text = renderAgentsMarkdown {
      title = "Claude Code Instructions";
      registries = [
        {
          name = "shared";
          sources = config.agents.rules;
        }
      ];
      order = config.agents.ruleOrder;
    };

    # The sandboxed `nono-claude` wrapper inherits claude's static fish-shipped completion via
    # `--wraps`. claude.fish is pure `complete -c claude` declarations with no binary invocation,
    # so this adds completion for the wrapper name at no runtime cost. Autoloaded by command name.
    ".config/fish/completions/nono-claude.fish".text = ''
      complete -c nono-claude --wraps claude
    '';
  };
}
