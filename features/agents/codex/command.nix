{ pkgs }:
let
  inherit (pkgs) lib;
in
mode:
lib.getExe (
  pkgs.writeShellApplication {
    name = "codex-${mode}";
    text = ''
      mode=${mode}
      codex=${lib.getExe pkgs.llm-agents.codex}
      ${builtins.readFile ./launch.sh}
    '';
  }
)
