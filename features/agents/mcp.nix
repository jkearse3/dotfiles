{
  lib,
  # Global HTTPS servers. Omit allow/deny to register in every client.
  servers ? { },
}:
let
  inherit (lib) mkOption types;
  clients = [
    "claude"
    "codex"
    "opencode"
  ];
  selector = mkOption {
    type = types.nullOr (types.listOf (types.enum clients));
    default = null;
  };
  serverType = types.submodule {
    options = {
      url = mkOption { type = types.strMatching "https://[^{}[:space:]]+"; };
      allow = selector;
      deny = selector;
    };
  };
  registry =
    (lib.evalModules {
      modules = [
        {
          _file = toString ./mcp.nix;
          options.servers = mkOption { type = types.attrsOf serverType; };
          config = { inherit servers; };
        }
      ];
    }).config.servers;

  validate =
    name: server:
    assert lib.assertMsg (builtins.match "[A-Za-z0-9_-]+" name != null) "Invalid MCP name ${name}";
    assert lib.assertMsg (
      server.allow == null || server.deny == null
    ) "MCP server ${name} specifies both allow and deny";
    server;

  # Force nested option checks even for excluded servers and unused clients.
  validated = builtins.deepSeq registry (lib.mapAttrs validate registry);
  forClient =
    client:
    let
      selected = lib.filterAttrs (
        _: s: (s.allow == null || lib.elem client s.allow) && (s.deny == null || !(lib.elem client s.deny))
      ) validated;
      names = map (lib.replaceStrings [ "-" ] [ "_" ]) (builtins.attrNames selected);
    in
    assert lib.assertMsg (lib.elem client clients) "Unknown MCP client ${client}";
    assert lib.assertMsg (lib.allUnique names) "MCP name collision for ${client}";
    lib.mapAttrs (_: s: { inherit (s) url; }) selected;
in
{
  claude = {
    name = "dotfiles-mcp";
    version = "1.0.0";
    description = "Shared remote MCP servers";
    author.name = "dotfiles";
    mcpServers = lib.mapAttrs (_: server: server // { type = "http"; }) (forClient "claude");
  };
  codex.mcp_servers = forClient "codex";
  opencode = lib.mapAttrs (_: server: server // { type = "remote"; }) (forClient "opencode");
}
