# Repository files that features read. A feature reads only files in its own
# directory (the lint-features check), so a file it needs from elsewhere in the
# repository reaches it through this option, which names every such file.
{ lib, ... }:
{
  options.dotfiles.repoFiles = lib.mkOption {
    type = lib.types.attrsOf lib.types.path;
    readOnly = true;
    default = {
      # The value-free SecretSpec registry: which secrets exist and which
      # consumer scope may resolve each.
      secretspec = ../secretspec.toml;
    };
    description = "Repository files outside features/ that features read, by name";
  };
}
