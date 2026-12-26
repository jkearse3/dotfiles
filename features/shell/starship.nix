{
  lib,
  pkgs,
  ...
}:
let
  jj-starship-prompt = pkgs.writeShellApplication {
    name = "jj-starship-prompt";
    runtimeInputs = [
      pkgs.jujutsu
      pkgs.starship
    ];
    text = builtins.readFile ./jj-starship-prompt.sh;
  };
in
{
  home.packages = [
    jj-starship-prompt
  ];
  programs.starship = {
    enable = true;
    settings = {
      "$schema" = "https://starship.rs/config-schema.json";
      add_newline = true;
      command_timeout = 1000;
      format = lib.concatStrings [
        "$username$hostname$directory"
        "$vcs$git_state$git_status$cmd_duration"
        "$line_break"
        "$character"
        "$line_break"
      ];
      directory = {
        truncate_to_repo = false;
        truncation_length = 5;
      };
      cmd_duration = {
        format = "[$duration]($style) ";
        style = "yellow";
        show_milliseconds = true;
        min_time = 0;
      };
      # Use one revision label. Git state and unsnapshotted edits remain
      # visible in colocated workspaces through the top-level format.
      vcs = {
        order = [
          "jj"
          "git"
        ];
        jj_modules = "\${custom.jj}";
        git_modules = "$git_branch$git_commit";
      };
      custom.jj = {
        command = "jj-starship-prompt";
        when = true;
        shell = [ "${pkgs.bash}/bin/sh" ];
        format = "$output ";
        unsafe_no_escape = true;
        description = "Combined jj status with per-segment ANSI colors";
      };
    };
  };
}
