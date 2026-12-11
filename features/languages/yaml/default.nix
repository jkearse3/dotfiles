# YAML's language server, and yq.
{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.yaml-language-server
    pkgs.yq-go
  ];
}
