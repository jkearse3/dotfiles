# Runs `tests/secure-enclave-keys-test.sh` against `secure_enclave_keys.py`
# with stand-ins for `sc_auth` and `ssh-keygen`, so it never touches the Secure
# Enclave or the user's `~/.ssh`. The test runs the script with the python3
# that `secure-enclave-keys.sh` runs, the one from the nixpkgs that flake.lock
# pins. The stand-ins and the test use macOS's own perl, ssh-keygen, stat, and pgrep,
# which a Darwin build reaches only with the sandbox off, as on this flake's
# Macs. `handleRelative` and `hostsHandleRelative` are where the script must
# install the git and hosts handles, relative to the home directory.
{
  bash,
  lib,
  python3,
  runCommand,
  handleRelative,
  hostsHandleRelative,
}:
runCommand "secure-enclave-keys-bootstrap" { meta.platforms = lib.platforms.darwin; } ''
  ${lib.getExe bash} ${./tests/secure-enclave-keys-test.sh} ${lib.getExe python3} ${./secure_enclave_keys.py} ${./tests/stubs} ${./tests/fixtures} ${lib.escapeShellArg handleRelative} ${lib.escapeShellArg hostsHandleRelative}
  touch "$out"
''
