# Bash as an interactive shell, with its language server, linter, and formatter.
{
  pkgs,
  ...
}:
{
  programs.bash.enable = true;

  home.packages = [
    pkgs.bash-language-server
    pkgs.shellcheck
    pkgs.shfmt
  ];
}
