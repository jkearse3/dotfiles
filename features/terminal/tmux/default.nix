{
  pkgs,
  ...
}:
{
  home.packages = [
    pkgs.tmux
  ];
  home.file = {
    ".config/tmux/tmux.conf".source =
      pkgs.runCommandLocal "tmux.conf" { nativeBuildInputs = [ pkgs.jq ]; }
        ''
          jq -ej --rawfile config ${./tmux.conf} '
            . as $palette | $config
            | gsub("@(?<name>[a-z0-9_]+)@"; $palette[.name] // error("Unknown Tokyo Night color: \(.name)"))
          ' ${pkgs.repo.tokyonight}/palette.json > "$out"
        '';
    ".config/tmux/plugins/resurrect".source =
      "${pkgs.tmuxPlugins.resurrect}/share/tmux-plugins/resurrect";
  };
}
