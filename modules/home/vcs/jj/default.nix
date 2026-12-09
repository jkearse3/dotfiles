{
  config,
  dotfilesPackages,
  lib,
  pkgs,
  ...
}:
{
  home = {
    packages = [
      dotfilesPackages.jjx
    ];

    # jj 0.47 deprecates `git.sign-on-push` in favor of
    # `revsets.git-sign-on-push`, which the vcs module's signing settings set, and
    # warns on every command while a config still sets the old key. Earlier jjx
    # versions wrote it into each workspace's repository config, so this rewrites
    # it there on every switch. Delete this step and ./migrate-jj-sign-on-push
    # once no machine's repository configs set `git.sign-on-push`, or once jj
    # stops accepting the old name.
    activation.migrateJjSignOnPush = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
      run ${lib.getExe (pkgs.callPackage ./migrate-jj-sign-on-push/package.nix { })} \
        ${lib.escapeShellArg "${config.xdg.configHome}/jj/repos"}
    '';

    # jjx copies git's `user.signingKey` into each workspace's repository config,
    # so configs keep whatever signing key path git had when jjx last ran. Two
    # earlier paths are repointed at the Secure Enclave git key's handle on
    # every switch: the 1Password signing selector, which jj can no longer sign
    # with, and ~/.ssh/git_secure_enclave, the handle's name before it took the
    # conventional `id_ecdsa_sk_rk_<label>` one. jjx writes the handle into new
    # and revisited workspaces itself. The program leaves the configs unchanged
    # and counts them while the handle is missing, a safeguard a switch never
    # reaches: the ssh module's checkGitKeyHandle step refuses the switch first,
    # and its migrateGitKeyHandleName step, which runs before this one, moves a
    # handle that still has the old name.
    # Delete this step and ./migrate-jj-signing-key once no machine's repository
    # configs name either old path.
    activation.migrateJjSigningKey =
      let
        migrate = lib.getExe (pkgs.callPackage ./migrate-jj-signing-key/package.nix { });
        repos = lib.escapeShellArg "${config.xdg.configHome}/jj/repos";
        handle = lib.escapeShellArg config.dotfiles.gitKey.handle;
      in
      lib.hm.dag.entryAfter
        [
          "writeBoundary"
          "migrateGitKeyHandleName"
        ]
        ''
          run ${migrate} ${repos} \
            ${lib.escapeShellArg "${config.home.homeDirectory}/.ssh/github_personal_signing.pub"} ${handle}
          run ${migrate} ${repos} \
            ${lib.escapeShellArg "${config.home.homeDirectory}/.ssh/git_secure_enclave"} ${handle}
        '';
  };

  programs = {
    jujutsu = {
      enable = true;
      settings = {
        ui = {
          diff-editor = ":builtin";
          paginate = "never";
          default-command = [
            "log"
            "--reversed"
          ];
        };
        aliases = {
          x = [
            "util"
            "exec"
            "--"
            "jjx"
          ];
          ss = [
            "show"
            "--stat"
          ];
          bs = [
            "log"
            "--stat"
            "--reversed"
            "-r"
            "branch()"
          ];
          # `jjx pull`: like `git pull --rebase`, fetch, then rebase the
          # unpushed changes under @ onto the newest version of what they sit
          # on. jjx pulls the workspace in JJ_WORKSPACE_ROOT, which `jj util
          # exec` sets, so -R is honored; other global options, such as
          # --at-op or --ignore-working-copy, are not forwarded.
          pull = [
            "util"
            "exec"
            "--"
            "jjx"
            "pull"
          ];
        };
        git.private-commits = ''bookmarks(glob:"backup-*")'';
        revsets.bookmark-advance-to = "closest_pushable(@)";
        revset-aliases = {
          "closest_bookmark(to)" = "heads(::to & bookmarks())";
          "closest_pushable(to)" =
            ''heads(::to & mutable() & ~description(exact:"") & (~empty() | merges()))'';
          # Skips past the branch's own bookmark to find the base bookmark below
          # it (stacking-aware). Falls back to trunk() when no base bookmark exists.
          "branch(rev)" = "heads((::(closest_bookmark(rev-)-) & bookmarks()) | trunk())..rev";
          "branch()" = "branch(@)";
          # jj's default trunk() without its root() fallback, then a local
          # main, master, or trunk bookmark for repositories without a remote.
          # Cloned repositories set their own trunk() and are unaffected.
          "trunk()" = ''
            coalesce(
              latest(
                remote_bookmarks(exact:"main", exact:"origin") |
                remote_bookmarks(exact:"master", exact:"origin") |
                remote_bookmarks(exact:"trunk", exact:"origin") |
                remote_bookmarks(exact:"main", exact:"upstream") |
                remote_bookmarks(exact:"master", exact:"upstream") |
                remote_bookmarks(exact:"trunk", exact:"upstream")
              ),
              latest(bookmarks(exact:"main") | bookmarks(exact:"master") | bookmarks(exact:"trunk")),
              root()
            )
          '';
        };
      };
    };

    fish.shellAliases = {
      jjbb = "jjx bookmark backup";
      jjbl = "jjx bookmark land";
      jjbp = "jjx bookmark push";
      jjbr = "jjx bookmark rebase";
    };
    zsh.shellAliases = {
      jjbb = "jjx bookmark backup";
      jjbl = "jjx bookmark land";
      jjbp = "jjx bookmark push";
      jjbr = "jjx bookmark rebase";
    };
  };
}
