{ pkgs, ... }:
{
  home.packages = [
    pkgs.repo.jj-ensure
    pkgs.repo.jj-backup
    pkgs.repo.jj-land
    pkgs.repo.jj-pull
  ];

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
          # util exec sets JJ_WORKSPACE_ROOT for -R. Other global flags stay with jj.
          backup = [
            "util"
            "exec"
            "--"
            "${pkgs.repo.jj-backup}/bin/jj-backup"
          ];
          land = [
            "util"
            "exec"
            "--"
            "${pkgs.repo.jj-land}/bin/jj-land"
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
          pull = [
            "util"
            "exec"
            "--"
            "${pkgs.repo.jj-pull}/bin/jj-pull"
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
      jjbb = "jj-backup";
      jjbl = "jj-land";
    };
    zsh.shellAliases = {
      jjbb = "jj-backup";
      jjbl = "jj-land";
    };
  };
}
