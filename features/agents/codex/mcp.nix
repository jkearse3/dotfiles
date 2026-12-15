# Keep the default profile available even when no server selects Codex.
{ pkgs, mcpConfigs, ... }:
{
  home.file.".codex/dotfiles.config.toml".source =
    (pkgs.formats.toml { }).generate "dotfiles.config.toml"
      mcpConfigs.codex;
}
