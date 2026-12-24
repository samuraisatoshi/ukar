import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CoreClient } from "../coreClient.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";

function toResult(r: unknown): CallToolResult {
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export const UKARCONFIG_TOOL_COUNT = 4;

/** Registers Ukar self-configuration tools on `server` (ukar-code profile). */
export function registerUkarConfigTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "config.get",
    {
      description:
        "Get a single Ukar config setting by key. Valid keys: ollama_url, default_model, thinking_tier, tool_output_format, rag_enabled, max_context_tokens, docsummary_allow_cloud.",
      inputSchema: { key: z.string() },
    },
    fwd("config.get"),
  );

  server.registerTool(
    "config.set",
    {
      description: "Set an Ukar config key to a new value. Persisted to config/ukar.yaml.",
      inputSchema: { key: z.string(), value: z.string() },
    },
    fwd("config.set"),
  );

  server.registerTool(
    "config.list",
    {
      description: "List all Ukar configuration settings and their current values.",
      inputSchema: {},
    },
    fwd("config.list"),
  );

  server.registerTool(
    "config.reset",
    {
      description: "Reset an Ukar config key to its default value.",
      inputSchema: { key: z.string() },
    },
    fwd("config.reset"),
  );
}
