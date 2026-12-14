import type {
  ExtensionAPI,
  McpServerConfig,
} from "@earendil-works/pi-coding-agent";
import { readFileSync } from "node:fs";

type RemoteServer = Extract<McpServerConfig, { url: string }> & {
  optionalHeaders?: Record<string, string>;
};

// Pi resolves references itself, but rejects references to unset variables.
function registration({
  optionalHeaders = {},
  ...config
}: RemoteServer): McpServerConfig {
  const headers: Record<string, string> = {};
  for (const [header, variable] of Object.entries(optionalHeaders)) {
    if (process.env[variable]) headers[header] = `\${${variable}}`;
  }
  return {
    exposure: "codemode",
    ...config,
    ...(Object.keys(headers).length > 0 && { headers }),
  };
}

export default function sharedMcp(pi: ExtensionAPI) {
  pi.on("session_start", () => {
    if (!pi.getCommands().some((c) => c.sourceInfo.path === "builtin:mcp"))
      return;

    const path = new URL("./servers.json", import.meta.url);
    const servers: Record<string, RemoteServer> = JSON.parse(
      readFileSync(path, "utf8"),
    );
    for (const [name, server] of Object.entries(servers)) {
      try {
        pi.registerMcpServer(name, registration(server));
      } catch (error) {
        console.error(`Could not register MCP server ${name}:`, error);
      }
    }
  });
}
