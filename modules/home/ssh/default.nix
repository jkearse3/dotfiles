{
  config,
  lib,
  ...
}:
let
  homeDirectory = config.home.homeDirectory;
  gitKeyHandle = config.dotfiles.gitKey.handle;
  hostsKeyHandle = config.dotfiles.hostsKey.handle;
  mkInternalPathOption =
    default: description:
    lib.mkOption {
      type = lib.types.nonEmptyStr;
      inherit default description;
      internal = true;
      readOnly = true;
    };
in
{
  # `bootstrap/secure-enclave-keys.sh` installs the handles of this Mac's
  # Secure Enclave keys here, each with its `.pub` beside it: `git` for GitHub
  # SSH and commit signing, and `hosts` for SSH logins to every other host. A
  # handle is the file OpenSSH uses to reach its key and holds no private key.
  # The script runs before Home Manager exists, so it writes the same paths
  # itself; the `secure-enclave-keys-bootstrap` check keeps them equal.
  options.dotfiles = {
    gitKey.handle = mkInternalPathOption "${homeDirectory}/.ssh/git_secure_enclave" "Handle of this Mac's Secure Enclave git key";
    hostsKey.handle = mkInternalPathOption "${homeDirectory}/.ssh/id_ecdsa_sk_rk_hosts" "Handle of this Mac's Secure Enclave hosts key";
  };

  config = {
    home = {
      # GitHub SSH and commit signing have no fallback, so a switch made before
      # the script ran would leave git failing. This runs before Home Manager
      # writes anything, so a refused switch changes nothing.
      activation.checkGitKeyHandle = lib.hm.dag.entryBefore [ "writeBoundary" ] ''
        if [ ! -f ${lib.escapeShellArg gitKeyHandle} ] || [ ! -f ${lib.escapeShellArg "${gitKeyHandle}.pub"} ]; then
          errorEcho "No Secure Enclave git key handle at ${gitKeyHandle}; nothing was changed. Run bootstrap/secure-enclave-keys.sh, add the key on GitHub, then switch again (see docs/ssh.md)."
          exit 1
        fi
      '';
    };

    programs.ssh = {
      enable = true;
      package = null;
      enableDefaultConfig = false;
      settings = {
        # Each host block offers exactly one of this Mac's Secure Enclave keys
        # and consults no agent: GitHub gets the `git` key, every other host
        # the `hosts` key. `IdentityFile` adds up across matching blocks, so
        # the second block excludes GitHub rather than matching `*`. A Mac
        # whose `hosts` handle is missing cannot log in to other hosts until
        # `bootstrap/secure-enclave-keys.sh` installs it.
        "github.com" = {
          HostName = "github.com";
          User = "git";
          IdentityFile = gitKeyHandle;
          IdentitiesOnly = true;
          IdentityAgent = "none";
          SecurityKeyProvider = "/usr/lib/ssh-keychain.dylib";
        };
        "* !github.com" = {
          IdentityFile = hostsKeyHandle;
          IdentitiesOnly = true;
          IdentityAgent = "none";
          SecurityKeyProvider = "/usr/lib/ssh-keychain.dylib";
        };
      };
    };
  };
}
