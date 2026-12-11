# The secrets feature's Home Manager half: SecretSpec, the 1Password CLI, and
# the `secrets.mkWrapper` factory consumers build launchers with.
{
  config,
  lib,
  pkgs,
  ...
}:
{
  options.secrets.mkWrapper = lib.mkOption {
    type = lib.types.functionTo lib.types.package;
    readOnly = true;
    description = ''
      Builds a launcher that runs `command` with the secret environment
      `environmentName` resolved from the committed manifest. Takes
      `{ name, environmentName, command }`; see
      `features/secrets/lib/mk-wrapper.nix`.
    '';
  };

  config = {
    # SecretSpec's manifest schema, scopes, optional secrets, and global
    # provider aliases are all relied on by the wrapper; reject older
    # releases early.
    assertions = [
      {
        assertion = lib.versionAtLeast pkgs.secretspec.version "0.18.0";
        message = "secretspec ${pkgs.secretspec.version} is older than the required 0.18.0 for the dotfiles secret wrappers";
      }
    ];

    # The manifest alone declares valid consumer scopes and provider
    # requirements. Consumers name a scope; machine-local state selects
    # the concrete provider.
    secrets.mkWrapper = import ./lib/mk-wrapper.nix {
      inherit lib pkgs;
      manifest = config.dotfiles.repoFiles.secretspec;
    };

    # `pkgs.devenv` bundles its own older `secretspec` binary, so raise
    # this one's install priority to win the profile collision and keep
    # the interactive `secretspec` at the version the wrappers require.
    home.packages = [
      (lib.hiPrio pkgs.secretspec)
      pkgs._1password-cli
    ];
  };
}
