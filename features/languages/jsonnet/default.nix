# Jsonnet, with its formatter and language server.
{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.go-jsonnet # Also provides jsonnetfmt.
    pkgs.jsonnet-language-server
  ];
}
