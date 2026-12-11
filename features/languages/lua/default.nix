# Lua's language server and formatter.
{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.lua-language-server
    pkgs.stylua
  ];
}
