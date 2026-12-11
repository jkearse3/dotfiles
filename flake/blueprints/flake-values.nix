# The values from this flake, other than packages, that every Home Manager and
# nix-darwin module of a blueprint may read, as typed read-only options under
# `dotfiles`. Both builders import this module; packages come from `pkgs`
# (`overlays/packages.nix`).
{ repoFiles }:
{ lib, ... }:
let
  inherit (lib) mkOption types;
in
{
  options.dotfiles = {
    nixConfig = mkOption {
      type = types.submodule {
        options = {
          extra-substituters = mkOption { type = types.listOf types.str; };
          extra-trusted-public-keys = mkOption { type = types.listOf types.str; };
        };
      };
      readOnly = true;
      description = ''
        The binary cache settings that `flake.nix` declares as `nixConfig`, so
        the home configuration can offer them to plain `nix` commands.
      '';
    };
    repoFiles = mkOption {
      type = types.attrsOf types.path;
      readOnly = true;
      description = ''
        Repository files outside a module's directory that it reads, by name;
        `flake/repo-files.nix` names them.
      '';
    };
  };

  config.dotfiles = {
    inherit (import ../../flake.nix) nixConfig;
    inherit repoFiles;
  };
}
