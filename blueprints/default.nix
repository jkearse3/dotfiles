# Declares concrete blueprints and the reusable workstation composition modules
# they select. `flake/blueprints/` calls this function and owns output
# construction and validation.
{ inputs }:
let
  # Personal commit identity shared by every blueprint. It signs with this Mac's
  # Secure Enclave key, whose handle path resolves from config, so this is a
  # function of the home module's config.
  personalIdentity = config: {
    name = "Johnnie Kearse III";
    email = "jkearse3@gmail.com";
    signingKey = config.dotfiles.gitKey.handle;
  };

  workstationHomeModule = {
    imports = [
      ../modules/home/agents
      ../modules/home/bash
      ../modules/home/build-deps
      ../modules/home/containers
      ../modules/home/database
      ../modules/home/gcp
      ../modules/home/go
      ../modules/home/hex
      ../modules/home/hunk
      ../modules/home/javascript
      ../modules/home/jsonnet
      ../modules/home/kdl
      ../modules/home/lua
      ../modules/home/markdown
      ../modules/home/media
      ../modules/home/neovim
      ../modules/home/nix
      ../modules/home/nono
      ../modules/home/playwright-cli
      ../modules/home/protobuf
      ../modules/home/python
      ../modules/home/resterm
      ../modules/home/rust
      ../modules/home/secrets
      ../modules/home/shell
      ../modules/home/ssh
      ../modules/home/terminal
      ../modules/home/toml
      ../modules/home/vcs
      ../modules/home/yaml
      ../modules/home/zk
    ];

    # Applications are managed outside Home Manager.
    targets.darwin.copyApps.enable = false;

    # Darwin lacks the Linux mandb tooling used to generate Home Manager caches.
    programs.man.generateCaches = false;
  };

  # Features under `features/` that every workstation blueprint applies.
  workstationFeatures = [ "rex" ];

  workstationDarwinModule = {
    imports = [
      ../modules/darwin/determinate-nix.nix
      ../modules/darwin/homebrew.nix
      ../modules/darwin/runtime-directory.nix
      ../modules/darwin/security.nix
      ../modules/darwin/shell.nix
    ];
  };
in
# Each declaration is a complete activation contract. Identity and state
# versions are repeated intentionally so blueprints can evolve independently;
# policy shared across declarations belongs in the composition modules above.
{
  # Unmarked member of the laptop-dev family: the development workstation for
  # every machine without variant tweaks. Secrets resolve through the
  # machine-local SecretSpec provider, so this one blueprint serves any
  # machine with no device-specific configuration identity.
  laptop-dev-default = {
    system = "aarch64-darwin";
    user = {
      name = "johnnie";
      homeDirectory = "/Users/johnnie";
    };
    home = {
      stateVersion = "26.05";
      module =
        { config, ... }:
        {
          imports = [ workstationHomeModule ];

          vcs.identityPolicy = {
            identities.personal = personalIdentity config;
            defaultIdentity = "personal";
          };
        };
    };
    darwin = {
      stateVersion = 5;
      module = workstationDarwinModule;
    };
    features = workstationFeatures;
  };

  # The laptop-dev family's work variant: the same workstation composition
  # plus repository-scoped work VCS identity from the private profile input.
  laptop-dev-work = {
    system = "aarch64-darwin";
    user = {
      name = "johnnie";
      homeDirectory = "/Users/johnnie";
    };
    home = {
      stateVersion = "26.05";
      module =
        { config, ... }:
        let
          inherit (inputs.dotfiles-private) workProfile;
        in
        {
          imports = [ workstationHomeModule ];

          vcs.identityPolicy = {
            identities.personal = personalIdentity config;
            defaultIdentity = "personal";
            identities.work = {
              name = "Johnnie Kearse III";
              inherit (workProfile) email;
              inherit (personalIdentity config) signingKey;
            };
            repositoryScopes = [
              {
                root = workProfile.repositoriesRoot;
                identity = "work";
              }
            ];
          };
        };
    };
    darwin = {
      stateVersion = 5;
      module = workstationDarwinModule;
    };
    features = workstationFeatures;
  };
}
