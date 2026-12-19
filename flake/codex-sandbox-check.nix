# Exercise the Codex launcher and nono wrapper together without starting a session.
{
  pkgs,
  lib,
  home,
}:
let
  profile = home.file.".config/nono/profiles/coding-agents.json".source;
  probe = pkgs.writeShellScriptBin "nono" ''
    printf '%s\n' "$@" | ${lib.getExe pkgs.jq} -Rs 'split("\n")'
  '';
  codex = import ../features/agents/codex {
    inherit pkgs;
    mcpConfigs.codex.mcp_servers = { };
    config = { inherit home; };
    mkAgentLaunchers = import ../features/agents/launch/mkAgentLaunchers.nix {
      inherit lib pkgs;
      mkSecretsWrapper = throw "Codex does not use a secret environment";
      mkNonoWrapper = import ../features/nono/mk-wrapper.nix {
        inherit lib;
        pkgs = pkgs // {
          nono = probe;
        };
        dockerConfig = "/unused";
      };
      agentInteractivePolicy.shellExports = "";
      agentLauncher =
        { commandLine, extraTmpdirVariables }:
        assert extraTmpdirVariables == [ ];
        "exec ${commandLine}";
    };
  };
  launcher = lib.findSingle (p: p.name == "nono-codex") null null codex.home.packages;
in
pkgs.runCommandLocal "check-codex-sandbox" { nativeBuildInputs = [ pkgs.jq ]; } ''
  state=${lib.escapeShellArg "${home.homeDirectory}/.codex"}
  jq -e --arg state "$state" '.filesystem | (.allow + .read) | index($state) == null' ${profile}
  export HOME="$TMPDIR/home"
  mkdir -p "$HOME" .nono
  check_grant() {
    ${lib.getExe launcher} | jq -e --arg profile "$1" --arg state "$state" '
      .[:index("--")] | index(["--profile", $profile]) != null and index(["--allow", $state]) != null'
  }
  check_grant coding-agents
  echo '{"extends":"coding-agents"}' > .nono/profile.json
  check_grant "$PWD/.nono/profile.json"
  touch "$out"
''
