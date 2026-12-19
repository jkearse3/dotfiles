# Render the managed JSONC layer. OpenCode keeps personal servers in opencode.json.
mcpServers:
builtins.toJSON (
  (builtins.fromJSON (builtins.readFile ./opencode.jsonc)) // { mcp.servers = mcpServers; }
)
