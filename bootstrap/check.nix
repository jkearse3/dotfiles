# Runs the Go tests in `secure-enclave-keys/`, which use stand-ins for macOS's
# `sc_auth`, `ssh-keygen`, and `sw_vers`, so they never touch the Secure Enclave
# or the user's `~/.ssh`. They build the program with `secure-enclave-keys.sh`
# too, with the Go that script runs, the one from the nixpkgs that flake.lock
# pins. Nothing gives them a Go module, so a program that imports more than the
# standard library fails here. `home` is the home directory of a home
# configuration, and `gitHandle` and `hostsHandle` are the handles its SSH uses,
# which the program must install.
{
  go,
  lib,
  runCommand,
  home,
  gitHandle,
  hostsHandle,
}:
runCommand "secure-enclave-keys-bootstrap"
  {
    nativeBuildInputs = [ go ];
    src = lib.fileset.toSource {
      root = ../.;
      fileset = lib.fileset.unions [
        ../go.mod
        ../go.sum
        ./secure-enclave-keys
        ./secure-enclave-keys.sh
      ];
    };
    env = {
      CGO_ENABLED = "0";
      CONFIGURED_GIT_HANDLE = gitHandle;
      CONFIGURED_HOME = home;
      CONFIGURED_HOSTS_HANDLE = hostsHandle;
      GOFLAGS = "-buildvcs=false";
      GOPROXY = "off";
      GOTOOLCHAIN = "local";
    };
    meta.platforms = lib.platforms.darwin;
  }
  ''
    export HOME="$TMPDIR/home"
    mkdir "$HOME"

    cd "$src"
    go test ./bootstrap/secure-enclave-keys

    touch "$out"
  ''
