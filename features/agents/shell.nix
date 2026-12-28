# Use the same shell for model-issued commands across frontends. Claude Code
# and OpenCode fall back to zsh when the login shell is fish.
{
  config,
  lib,
  pkgs,
  ...
}:
let
  # Keep the macOS command dialect rules/environment.md states true.
  gnuTools = with pkgs; [
    coreutils
    gnused
    gawk
    gnugrep
    findutils
  ];
  # Keep every tool rules/environment.md lists installed.
  listedTools = [
    pkgs.ast-grep
    pkgs.comma-with-db
    pkgs.fd
    pkgs.nix-index-with-db
    pkgs.ripgrep
    pkgs.yq-go
  ];
  missing = lib.filter (tool: !(lib.elem tool config.home.packages));
  missingTools = missing gnuTools;
  missingListedTools = missing listedTools;
in
{
  options.agents.shellPath = lib.mkOption {
    internal = true;
    type = lib.types.str;
    readOnly = true;
    default = "${config.home.profileDirectory}/bin/zsh";
    description = "Absolute path of the zsh that agent frontends run shell commands in.";
  };

  config = {
    assertions = [
      {
        assertion = pkgs.stdenv.hostPlatform.isDarwin;
        message = "the agent environment rule says the machine runs macOS; make it name this blueprint's OS";
      }
      {
        assertion = missingTools == [ ];
        message = "the agent environment rule lists GNU tools the home profile does not install: ${
          lib.concatMapStringsSep ", " lib.getName missingTools
        }";
      }
      {
        assertion = missingListedTools == [ ];
        message = "the agent environment rule lists tools the home profile does not install: ${
          lib.concatMapStringsSep ", " lib.getName missingListedTools
        }";
      }
    ];

    home.packages = [
      pkgs.zsh
      pkgs.bashInteractive
    ];
  };
}
