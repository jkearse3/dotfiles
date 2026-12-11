# TOML's formatter and language server, Taplo.
{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.taplo
  ];
}
