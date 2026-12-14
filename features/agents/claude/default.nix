# Claude Code asset delivery: the wrapper, the settings pin, and the files
# rendered into `~/.claude`. See `pinnedSettingsPath` for why settings reach
# Claude Code as a flag rather than as a file in the home directory, and
# `settings-overlay.sh` for how the machine-local file overrides the pin.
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

  pinnedSettings = builtins.fromJSON (builtins.readFile ./settings.json);

  # Every path the pin carries, with the value at it. The walk descends into
  # objects only: Claude Code unions arrays across layers and merges objects
  # leaf by leaf, so neither can be weakened from below and neither needs
  # classifying. Scalars are the entire surface a machine-local file can take
  # over.
  pinnedEntries =
    let
      walk =
        path: value:
        lib.optional (path != [ ]) { inherit path value; }
        ++ lib.optionals (builtins.isAttrs value) (
          lib.concatLists (lib.mapAttrsToList (name: walk (path ++ [ name ])) value)
        );
    in
    walk [ ] pinnedSettings;

  pinnedScalarPaths = map (entry: lib.concatStringsSep "." entry.path) (
    lib.filter (entry: !(builtins.isAttrs entry.value || builtins.isList entry.value)) pinnedEntries
  );

  # Paths reach the overlay dot-joined, so a settings key containing a dot would
  # encode ambiguously and could delete the wrong path. No Claude Code key
  # carries one today; if one ever does, switch the argv encoding to JSON rather
  # than special-case the key.
  dottedPinnedKeys = lib.filter (lib.hasInfix ".") (lib.concatMap (entry: entry.path) pinnedEntries);

  # The pinned scalars the machine may not take over, because each grants
  # capability rather than expressing a preference and `~/.claude/settings.json`
  # is writable from inside the `coding-agents` sandbox. Handing
  # `permissions.defaultMode` over would let an agent select `bypassPermissions`
  # for the next launch.
  #
  # `permissions` needs no entry beyond `defaultMode`: its `allow`, `deny`,
  # `ask`, and `additionalDirectories` are arrays, which a machine can only add
  # to.
  #
  # Enforcement reaches only leaves the pin carries. A capability leaf it
  # does not pin — `apiKeyHelper`, an `env` entry, `hooks`, or
  # `statusLine.command`, which Claude Code runs outside the sandbox on every
  # refresh — falls through to the machine-local file like any unpinned leaf,
  # and entries a machine appends to `permissions.allow` or
  # `additionalDirectories` take effect under array union. No settings layer
  # can close those additive channels, `policySettings` included, because
  # union and per-leaf merge only ever add; a sandbox rule on the file could,
  # at the cost of its role as the runtime-write target. That residue is
  # accepted.
  enforcedPaths = [
    "permissions.defaultMode"
  ];

  # Pinned scalars the overlay hands to the machine-local file once that file
  # defines them, so the pinned value is a default rather than a ceiling. These
  # are preferences only: none of them widens what Claude Code is allowed to do
  # or gets anything executed, which is the bar to clear before a path lands
  # here, because `~/.claude/settings.json` is writable from inside the sandbox.
  machineOverridablePaths = [
    "agentPushNotifEnabled"
    "attribution.commit"
    "attribution.pr"
    "attribution.sessionUrl"
    "autoCompactWindow"
    "autoMemoryEnabled"
    "disableAgentView"
    "editorMode"
    "idleCompaction"
    "model"
    "modelSettings.claude-opus-5-5.effortLevel"
    "outputStyle"
    "promptSuggestionEnabled"
    "skipAutoPermissionPrompt"
    "theme"
    "tui"
    "verbose"
  ];

  # A typo demotes an enforced path to a silent fall-through, and eval is the
  # only place that can catch it.
  missingEnforcedPaths = lib.filter (
    path: !(lib.hasAttrByPath (lib.splitString "." path) pinnedSettings)
  ) enforcedPaths;

  # Pinning a scalar without classifying it would decide by default that the
  # machine may override it, which is the wrong default for a scalar that grants
  # capability rather than expressing a preference — a future `apiKeyHelper` or
  # a `defaultMode` sibling would hand over silently. Force the classification
  # at eval instead.
  #
  # `$schema` is an editor annotation rather than a setting, so it is exempt: it
  # stays in the payload and Claude Code ignores it either way. It could not join
  # `machineOverridablePaths` even so, because that list is interpolated into the
  # launch wrapper and shellcheck rejects the resulting `'$schema'` as SC2016 —
  # as it would any future key carrying a `$` or a backtick.
  unclassifiedPinnedPaths = lib.subtractLists (
    enforcedPaths ++ machineOverridablePaths ++ [ "$schema" ]
  ) pinnedScalarPaths;

  contradictoryPinnedPaths = lib.intersectLists enforcedPaths machineOverridablePaths;

  pinnedPermissionRules = lib.concatMap (behavior: pinnedSettings.permissions.${behavior} or [ ]) [
    "allow"
    "deny"
    "ask"
  ];

  # `Read` and `Edit` rule contents are the only ones Claude Code resolves as
  # paths, and a lone leading slash anchors them at the directory holding the
  # settings file they came from — which under the pin is a Nix store directory,
  # or nothing at all once the overlay passes the payload as a JSON string. The
  # `//`, `~/`, and bare-relative forms all anchor somewhere independent of that
  # file, so the single-slash form is the only one to reject.
  storeAnchoredRules = lib.filter (
    rule: builtins.match "(Read|Edit)\\(/([^/].*)?\\)" rule != null
  ) pinnedPermissionRules;

  # Claude Code resolves `--settings` at `flagSettings` precedence, above user,
  # project, and project-local settings. Resolution is per leaf rather than per
  # top-level key: nested objects merge leaf by leaf across layers, and arrays
  # union. A leaf absent from this file therefore falls through to
  # `~/.claude/settings.json`, which is left unmanaged, machine-local, and
  # writable, so runtime writes (`/model`, `/config`, user-scope permission
  # grants) land there instead of in this repository's working tree.
  #
  # Because arrays union, a machine can only add to `allow`, `deny`, `ask`, and
  # `additionalDirectories`, never remove from them, and a `deny` or `ask`
  # pinned here beats an `allow` from a lower-precedence source. The pinned
  # rules are therefore unweakenable without any help from the overlay.
  #
  # Union runs the other way too, so a repository's own `.claude/settings.json`
  # can add rules the pin has no reason to carry everywhere — this repository's
  # `Bash(nix flake check)` and similar rules live there rather than here. That
  # direction is trust-gated where the pin is not: Claude Code discards
  # project-scope `permissions.allow` and `additionalDirectories` entries, and
  # says so on stderr, until the workspace is trusted. An untrusted checkout
  # therefore prompts for those rules rather than losing them.
  #
  # A leaf pinned here would otherwise shadow the machine-local file with no
  # indication in the UI: `/config` and `/model` still change the running
  # session and still report success, but what they persist lands in the
  # shadowed file and is gone at the next launch. `settings-overlay.sh` resolves
  # that for every path in `machineOverridablePaths`, leaving the pinned value
  # as a default that a machine-local write replaces. Making an enforced path
  # stick still means editing `settings.json` and running a Home Manager switch.
  #
  # Precedence, per-leaf resolution, and array unioning are undocumented Claude
  # Code internals. The build probe below checks inline JSON and scalar
  # precedence through `get_settings`. It does not exercise permission rule
  # union or how Claude Code resolves competing rules when a tool runs.
  pinnedSettingsPath =
    assert lib.assertMsg (missingEnforcedPaths == [ ])
      "claude settings.json is missing enforced paths: ${lib.concatStringsSep ", " missingEnforcedPaths}";
    assert lib.assertMsg (dottedPinnedKeys == [ ])
      "claude settings.json pins keys containing a dot, which the overlay's dot-joined path encoding cannot express; switch that encoding to JSON before pinning them: ${lib.concatStringsSep ", " dottedPinnedKeys}";
    assert lib.assertMsg (storeAnchoredRules == [ ])
      "claude settings.json permission rules would anchor under the Nix store; use `//`, `~/`, or a working-directory-relative path: ${lib.concatStringsSep ", " storeAnchoredRules}";
    assert lib.assertMsg (unclassifiedPinnedPaths == [ ])
      "claude settings.json pins scalars that are neither enforced nor machine-overridable; add each to enforcedPaths or machineOverridablePaths: ${lib.concatStringsSep ", " unclassifiedPinnedPaths}";
    assert lib.assertMsg (contradictoryPinnedPaths == [ ])
      "claude settings paths are both enforced and machine-overridable: ${lib.concatStringsSep ", " contradictoryPinnedPaths}";
    ./settings.json;

  # Left unmanaged so Claude Code can write it, and read at launch to decide
  # which pinned keys step aside for this machine.
  machineSettingsPath = "${config.home.homeDirectory}/.claude/settings.json";

  # Mods are Claude Code plugins built from function hooks. Each child folder of
  # `./mods` holding `.claude-plugin/plugin.json` loads at launch as a
  # `--plugin-dir` would. The installed folder is a read-only store copy, so a
  # mod edit reaches it only at the next switch. Setting CLAUDE_MODS_DIR to a
  # checkout's `mods` folder loads that folder's mods instead, so a session
  # hot-reloads a mod as it is saved and Claude Code can write its
  # `.claude-plugin/types/` declarations there.
  modsPath = "${config.home.homeDirectory}/.claude/mods";
  mcpManifest = pkgs.writeText "plugin.json" (builtins.toJSON mcpConfigs.claude);
  mods = pkgs.runCommandLocal "claude-mods" { } ''
    mkdir -p "$out/dotfiles-mcp/.claude-plugin"
    cp -R ${./mods}/. "$out/"
    cp ${mcpManifest} "$out/dotfiles-mcp/.claude-plugin/plugin.json"
  '';

  settingsOverlay = pkgs.writeShellApplication {
    name = "claude-settings-overlay";
    runtimeInputs = [ pkgs.jq ];
    text = builtins.readFile ./settings-overlay.sh;
  };

  # The overlay decides what reaches `--settings`, so a regression there hands
  # over a key quietly rather than failing. Gate the script behind its fixtures
  # and hand the launch wrappers the checked path.
  checkedSettingsOverlay =
    pkgs.runCommandLocal "claude-settings-overlay-checked"
      {
        nativeBuildInputs = [ pkgs.jq ];
      }
      ''
        bash ${./settings-overlay-test.sh} ${settingsOverlay}/bin/claude-settings-overlay
        ln -s ${settingsOverlay} "$out"
      '';

  claude-wrapped = pkgs.symlinkJoin {
    name = "claude-code-wrapped";
    paths = [
      pkgs.llm-agents.claude-code
    ];
    buildInputs = [
      pkgs.makeWrapper
    ];
    nativeBuildInputs = [
      pkgs.coreutils
      pkgs.jq
    ];
    postBuild = ''
      # Query settings without sending a prompt or using real credentials.
      fixture=$(mktemp -d)
      mkdir -p "$fixture/home/.claude" "$fixture/project/.claude"
      printf '%s\n' '{"model":"haiku"}' > "$fixture/home/.claude/settings.json"
      printf '%s\n' '{"model":"opus"}' > "$fixture/project/.claude/settings.json"
      printf '%s\n' '{"model":"haiku"}' > "$fixture/project/.claude/settings.local.json"

      if ! (
        cd "$fixture/project" || exit
        export HOME="$fixture/home" CLAUDE_CONFIG_DIR="$fixture/home/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        export ANTHROPIC_BASE_URL=http://127.0.0.1:1 ANTHROPIC_API_KEY=fixture
        printf '%s\n' '{"type":"control_request","request_id":"settings","request":{"subtype":"get_settings"}}' |
          timeout 15s "$out/bin/claude" --print --verbose --no-session-persistence \
            --input-format stream-json --output-format stream-json --settings '{"model":"sonnet"}'
      ) > "$fixture/response.jsonl"; then
        echo "Claude Code did not answer the settings precedence probe with inline --settings JSON" >&2
        exit 1
      fi
      if ! jq -se '
        any(.[]; .type == "control_response" and .response.request_id == "settings"
          and .response.subtype == "success" and (.response.response |
            .effective.model == "sonnet" and (.sources |
              any(.[]; .source == "userSettings" and .settings.model == "haiku")
              and any(.[]; .source == "projectSettings" and .settings.model == "opus")
              and any(.[]; .source == "localSettings" and .settings.model == "haiku"))))
      ' "$fixture/response.jsonl" > /dev/null; then
        echo "Claude Code did not resolve inline --settings above the user, project, and project-local model settings" >&2
        cat "$fixture/response.jsonl" >&2
        exit 1
      fi

      # `CLAUDE_CODE_SHELL` pins the Bash tool's shell; without it Claude Code
      # detects one from `$SHELL`, and fish is not a shell it accepts.
      wrapProgram $out/bin/claude \
        --set CLAUDE_CODE_DISABLE_BACKGROUND_TASKS 1 \
        --set CLAUDE_CODE_SHELL ${config.agents.shellPath} \
        --set CLAUDE_CONFIG_DIR ${config.home.homeDirectory}/.claude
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
    runtimeInputs = [ checkedSettingsOverlay ];
    setup = ''
      # `--settings` precedes "$@" so an explicit flag from the caller still
      # wins. That rests on one more undocumented behavior: a later
      # `--settings` occurrence displaces an earlier one entirely, rather
      # than the first winning or the two payloads merging per leaf. The
      # overlay absorbs an unusable machine-local file on its own;
      # the fallback here covers the overlay itself failing, which must not be
      # able to strand a launch without the pin.
      settings=$(claude-settings-overlay \
        ${pinnedSettingsPath} \
        ${lib.escapeShellArg machineSettingsPath} \
        ${lib.escapeShellArgs machineOverridablePaths}) || settings=${pinnedSettingsPath}

      # CLAUDE_MODS_DIR replaces the installed mods rather than adding to
      # them, so a checkout's copy of a mod never loads beside the installed
      # copy of the same plugin.
      mods_dir=${lib.escapeShellArg modsPath}
      if [ -n "''${CLAUDE_MODS_DIR-}" ]; then
        if [ ! -d "$CLAUDE_MODS_DIR" ]; then
          echo "claude: CLAUDE_MODS_DIR is not a directory: $CLAUDE_MODS_DIR" >&2
          exit 1
        fi
        mods_dir=$CLAUDE_MODS_DIR
      fi

      # Appended to rather than replaced, so a caller's own folders still load.
      # The installed mods are dropped from the inherited list: this launcher
      # exports it, so a claude started inside a session would otherwise load
      # them twice, or beside the CLAUDE_MODS_DIR copies they stand in for.
      plugin_dirs=
      IFS=: read -r -a inherited_plugin_dirs <<<"''${CLAUDE_CODE_PLUGIN_DIRS-}"
      for dir in "''${inherited_plugin_dirs[@]}"; do
        case $dir in
          ${lib.escapeShellArg modsPath}/*) ;;
          *) plugin_dirs=''${plugin_dirs:+$plugin_dirs:}$dir ;;
        esac
      done
      for manifest in "$mods_dir"/*/.claude-plugin/plugin.json; do
        [ -f "$manifest" ] || continue
        plugin_dirs=''${plugin_dirs:+$plugin_dirs:}''${manifest%/.claude-plugin/plugin.json}
      done
      if [ -n "$plugin_dirs" ]; then
        export CLAUDE_CODE_PLUGIN_DIRS="$plugin_dirs"
      fi
    '';
    extraArguments = ''--settings "$settings"'';
    extraTmpdirVariables = [ "CLAUDE_CODE_TMPDIR" ];
  };
in
{
  imports = [
    ../skills.nix
    ../rules.nix
    ../shell.nix
  ];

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
    # the settings pin, which now lives in the wrapper rather than in flags
    # baked into `claude-wrapped`.
    ".local/bin/claude".source = "${claudeLaunchers.launcher}/bin/claude";

    # `.claude/settings.json` is deliberately absent: the pinned copy arrives
    # through the wrapper flag, leaving the home path free for Claude Code's
    # own runtime writes and for machine-local overrides of unenforced keys.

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
