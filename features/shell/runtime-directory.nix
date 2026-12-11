# The per-user runtime directory that XDG_RUNTIME_DIR points at, as one module
# per half around the parent directory they share: `darwin` creates the
# directory, and `homeManager` exports the variable once it does. darwin.nix and
# home-manager.nix import them.
let
  # macOS empties /var/run at every boot, so the directories are ephemeral like
  # Linux's tmpfs /run/user.
  runtimeDirectoryParent = "/var/run/user";
in
{
  darwin =
    { config, lib, ... }:
    let
      # launchd's dirs_cleaner empties /var/run at every boot and nothing prunes it
      # during uptime, so a directory there is ephemeral like Linux's tmpfs
      # /run/user/$UID. /var/run is writable only by root, so the system creates
      # the user's directory. It is named after the uid looked up on this machine,
      # since the same account can have a different uid on each machine. The
      # script refuses a symlink or a non-directory rather than chown whatever is
      # there. It calls macOS's own tools by absolute path so it needs neither the
      # Nix store nor a PATH. This module only creates the directory; it does not
      # set XDG_RUNTIME_DIR.
      prepareRuntimeDirectory = ''
        # Each `mkdir -p` creates at most its last level, which `-m` covers; `-p`
        # lets the boot daemon and activation run concurrently.
        # shellcheck disable=SC2174
        set -eu
        name=${lib.escapeShellArg config.system.primaryUser}
        parent=${lib.escapeShellArg runtimeDirectoryParent}
        uid=$(/usr/bin/id -u "$name")
        gid=$(/usr/bin/id -g "$name")
        dir="$parent/$uid"

        /bin/mkdir -p -m 755 "$parent"
        if [ -L "$parent" ] || [ ! -d "$parent" ] || [ "$(/usr/bin/stat -f %u "$parent")" != 0 ]; then
          echo "xdg-runtime-dir: $parent is not a directory owned by root" >&2
          exit 1
        fi

        if [ -L "$dir" ] || { [ -e "$dir" ] && [ ! -d "$dir" ]; }; then
          echo "xdg-runtime-dir: $dir exists and is not a directory" >&2
          exit 1
        fi
        /bin/mkdir -p -m 700 "$dir"
        /usr/sbin/chown "$uid:$gid" "$dir"
        /bin/chmod 700 "$dir"
      '';
    in
    {
      # Recreates the directory after each boot empties /var/run. Setting
      # ProgramArguments directly, rather than `script` or `command`, avoids
      # nix-darwin's wait for the Nix store. A failed start is retried until it
      # succeeds. launchd does not order system daemons before login, so the
      # directory can appear after the user's session has started.
      launchd.daemons.xdg-runtime-dir.serviceConfig = {
        ProgramArguments = [
          "/bin/sh"
          "-c"
          prepareRuntimeDirectory
        ];
        RunAtLoad = true;
        KeepAlive.SuccessfulExit = false;
      };

      # Creates the directory as soon as the configuration is activated, without
      # waiting for a reboot. It runs early, before activation changes anything
      # else, so a refusal stops activation instead of leaving it half applied.
      system.activationScripts.extraActivation.text = ''
        /bin/sh -c ${lib.escapeShellArg prepareRuntimeDirectory}
      '';
    };

  homeManager =
    { lib, pkgs, ... }:
    let
      # macOS's tmp_cleaner deletes /tmp files untouched for 3 days and dirhelper
      # does the same under `$TMPDIR`, which orphans long-running processes such as
      # devenv process stacks whose bookkeeping lives under
      # `$XDG_RUNTIME_DIR/devenv-<hash>` and otherwise falls back to /tmp
      # (cachix/devenv#3316). launchd's dirs_cleaner empties /var/run at every boot
      # and nothing prunes it during uptime, so the nix-darwin configuration creates
      # this directory there, mirroring Linux's tmpfs /run/user/$UID. Keep the path
      # short: macOS caps Unix socket paths at 104 characters. The directory is
      # named after the uid, which is looked up when used because the same account
      # can have a different uid on each machine.
      posixRuntimeDirectory = "${runtimeDirectoryParent}/$(/usr/bin/id -u)";

      # The variable is exported only once the system has created the directory
      # for this user, so a Home Manager switch before the nix-darwin one, or a
      # login before the boot daemon has run, leaves programs on their own
      # fallbacks instead of pointing them at a missing or foreign directory.
      posixIsRuntimeDirectoryReady =
        directory: ''[ -d "${directory}" ] && [ ! -L "${directory}" ] && [ -O "${directory}" ]'';

      # Each shell sets the variable itself rather than through Home Manager's
      # session variables, whose guard is skipped when a parent process exported
      # `__HM_SESS_VARS_SOURCED` before the variable existed (e.g. a long-running
      # terminal multiplexer server). An inherited non-empty value is left alone.
      posixRuntimeDirectoryFallback = ''
        if [ -z "''${XDG_RUNTIME_DIR-}" ]; then
          xdg_runtime_dir="${posixRuntimeDirectory}"
          if ${posixIsRuntimeDirectoryReady "$xdg_runtime_dir"}; then export XDG_RUNTIME_DIR="$xdg_runtime_dir"; fi
          unset xdg_runtime_dir
        fi
      '';
      fishRuntimeDirectoryFallback = ''
        if test -z "$XDG_RUNTIME_DIR"
          set -l xdg_runtime_dir "${runtimeDirectoryParent}/"(/usr/bin/id -u)
          if test -d "$xdg_runtime_dir"; and not test -L "$xdg_runtime_dir"; and test -O "$xdg_runtime_dir"
            set -gx XDG_RUNTIME_DIR "$xdg_runtime_dir"
          end
        end
      '';
    in
    lib.mkIf pkgs.stdenv.hostPlatform.isDarwin {
      # Only the system can create the directory, so activation warns rather than
      # fails when it is missing.
      home.activation.runtimeDirectory = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
        xdg_runtime_dir="${posixRuntimeDirectory}"
        if ! { ${posixIsRuntimeDirectoryReady "$xdg_runtime_dir"}; }; then
          warnEcho "$xdg_runtime_dir is not a directory owned by $(/usr/bin/id -un), so XDG_RUNTIME_DIR stays unset; run nix run .#switch-system to create it"
        fi
        unset xdg_runtime_dir
      '';

      programs = {
        fish.shellInit = fishRuntimeDirectoryFallback;
        zsh.envExtra = posixRuntimeDirectoryFallback;
        bash = {
          profileExtra = posixRuntimeDirectoryFallback;
          bashrcExtra = posixRuntimeDirectoryFallback;
        };
      };

      # Apps that launchd starts in the GUI session (Ghostty, Conductor, and the
      # processes they spawn before any shell runs) never read shell configuration,
      # so this login agent exports the variable into the session's launchd
      # environment. Only apps launched after it runs inherit it: running apps need
      # a relaunch, and apps macOS restores at login can start before it. Skipping
      # the Nix store wait runs it through a launcher named after the agent, so
      # Login Items shows that name rather than "sh". launchd does not guarantee
      # that the system's boot daemon runs before login, so a failed start is
      # retried until the directory exists and is owned by the user, which also
      # covers a Home Manager switch made before the nix-darwin one.
      launchd.agents.xdg-runtime-dir = {
        enable = true;
        waitForNixStore = false;
        config = {
          ProgramArguments = [
            "/bin/sh"
            "-c"
            ''dir="${posixRuntimeDirectory}" && ${posixIsRuntimeDirectoryReady "$dir"} && exec /bin/launchctl setenv XDG_RUNTIME_DIR "$dir"''
          ];
          RunAtLoad = true;
          KeepAlive.SuccessfulExit = false;
        };
      };
    };
}
