{
  lib,
  # Global HTTPS servers. Omit allow/deny to register in every client.
  servers ? {
    exa = {
      url = "https://mcp.exa.ai/mcp";
      allow = [ "pi" ];
      pi = {
        timeout = 60;
        exposure = "hidden";
        toolExposure.web_search_exa = "direct";
        optionalHeaders.x-api-key = "EXA_API_KEY";
      };
    };
  },
}:
let
  # Bind secret references to their destination, independently of server names.
  allowedHeaders = {
    "https://mcp.exa.ai/mcp".x-api-key = "EXA_API_KEY";
  };

  inherit (lib) mkOption types;
  clients = [
    "claude"
    "codex"
    "opencode"
    "pi"
  ];
  optional =
    type:
    mkOption {
      type = types.nullOr type;
      default = null;
    };
  selector = types.listOf (types.enum clients);
  exposure = types.enum [
    "codemode"
    "deferred"
    "direct"
    "hidden"
  ];
  piOptions = types.submodule {
    options = {
      timeout = optional types.ints.positive; # seconds
      exposure = optional exposure;
      toolExposure = optional (types.attrsOf exposure);
      optionalHeaders = optional (types.attrsOf types.str);
    };
  };
  serverType = types.submodule {
    options = {
      url = mkOption { type = types.strMatching "https://[^{}[:space:]]+"; };
      allow = optional selector;
      deny = optional selector;
      pi = mkOption {
        type = piOptions;
        default = { };
      };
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
    let
      headers = if server.pi.optionalHeaders == null then { } else server.pi.optionalHeaders;
      allowed = allowedHeaders.${server.url} or { };
    in
    assert lib.assertMsg (builtins.match "[A-Za-z0-9_-]+" name != null) "Invalid MCP name ${name}";
    assert lib.assertMsg (
      server.allow == null || server.deny == null
    ) "MCP server ${name} specifies both allow and deny";
    assert lib.assertMsg (
      allowed // headers == allowed
    ) "Unapproved MCP credential destination for ${name}";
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
    lib.mapAttrs (
      _: s: { inherit (s) url; } // lib.filterAttrs (_: value: value != null) (s.${client} or { })
    ) selected;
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
  opencode = (lib.importJSON ./opencode/opencode.jsonc) // {
    mcp.servers = lib.mapAttrs (_: server: server // { type = "remote"; }) (forClient "opencode");
  };
  pi = forClient "pi";
}
