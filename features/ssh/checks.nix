# The ssh feature's checks, which `flake/features.nix` registers as
# `ssh-<name>`.
{ pkgs, ... }:
let
  guard = pkgs.writeText "check-git-key-handle.sh" (
    import ./check-git-key-handle.nix {
      inherit (pkgs) lib;
      gitKeyHandle = "handle";
    }
  );
in
{
  # Runs the switch's git key guard with each combination of the handle and its
  # `.pub` present.
  check-git-key-handle = pkgs.runCommandLocal "check-git-key-handle" { } ''
    errorEcho() { echo "$*" >&2; }

    # expect <exit status> [file...]: runs the guard where only those files exist.
    expect() {
      local expected=$1 status=0
      shift
      rm -f handle handle.pub
      if (($# > 0)); then touch "$@"; fi
      (source ${guard}) || status=$?
      if ((status != expected)); then
        echo "with files '$*': exit $status, expected $expected" >&2
        exit 1
      fi
    }

    expect 0 handle handle.pub
    expect 1 handle
    expect 1 handle.pub
    expect 1
    touch "$out"
  '';
}
