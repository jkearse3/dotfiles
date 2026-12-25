{ pkgs, ... }:
let
  # Exercise the same server selection in the registry and the Codex CLI.
  url = "https://example.invalid/mcp";
  fixture = import ./mcp.nix {
    inherit (pkgs) lib;
    servers = {
      everyone = { inherit url; };
      only = {
        inherit url;
        allow = [ "opencode" ];
      };
      except = {
        inherit url;
        deny = [ "claude" ];
      };
      codexOnly = {
        inherit url;
        allow = [ "codex" ];
      };
    };
  };
  mcpInputs = { inherit pkgs fixture url; };
in
import ./claude/checks.nix { inherit pkgs; }
// import ./codex/checks.nix mcpInputs
// import ./mcp-checks.nix mcpInputs
