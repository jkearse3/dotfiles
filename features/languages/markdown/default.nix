# Markdown's language server.
{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.markdown-oxide
  ];
}
