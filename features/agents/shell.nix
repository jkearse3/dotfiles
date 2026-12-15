# Use the same shell for model-issued commands across frontends. Claude Code
# and OpenCode fall back to zsh when the login shell is fish, and Pi defaults
# to /bin/bash, which is bash 3.2 on macOS.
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
  # Keep every tool rules/shell-tools.md lists installed.
  listedTools = [
    pkgs.mermaid-ascii.default
    pkgs.repo.ports
    pkgs.repo.token-count
    pkgs.ast-grep
    pkgs.comma-with-db
    pkgs.difftastic
    pkgs.fd
    pkgs.jq
    pkgs.moreutils-without-parallel
    pkgs.nix-index-with-db
    pkgs.ripgrep
    pkgs.tokei
    pkgs.hyperfine
    pkgs.yq-go
  ];
  missing = lib.filter (tool: !(lib.elem tool config.home.packages));
  missingTools = missing gnuTools;
  missingListedTools = missing listedTools;
in
{
  imports = [ ./rules.nix ];

  options.agents.shellPath = lib.mkOption {
    internal = true;
    type = lib.types.str;
    readOnly = true;
    default = "${config.home.profileDirectory}/bin/zsh";
    description = ''
      Absolute path of the zsh that agent frontends run shell commands in.

      It points into the home profile rather than the Nix store so frontends
      that persist it in their own mutable settings, such as pi, keep a path
      that survives garbage collection across generations.
    '';
  };

  config = {
    assertions = [
      {
        # Pi's system prompt names no OS, so rules/environment.md states it.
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
        message = "the agent tools rule lists tools the home profile does not install: ${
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
