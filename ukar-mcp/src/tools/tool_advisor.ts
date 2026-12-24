/**
 * Tool Advisor MCP tool — routes an intent to the best matching tools via Oracle RAG.
 *
 * Tools (1):
 *   tool-advisor — intent→tool routing with 24h cache; ~90% token savings on repeat lookups
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Number of tools registered by registerToolAdvisorTools. */
export const TOOL_ADVISOR_TOOL_COUNT = 1;

/** Registers the tool-advisor tool on `server`. */
export function registerToolAdvisorTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "tool-advisor",
    {
      description:
        "Route an intent to the best matching UKAR tools using Oracle RAG index. Returns ranked tool list with confidence scores. 24h cache — ~90% token savings on repeated lookups. Returns {tools: [{name, description, score}], cache_hit}.",
      inputSchema: {
        intent: z.string().min(1).describe("Natural language description of what you want to accomplish"),
        workspace_id: z.string().optional().describe("Scope results to a specific workspace"),
        top_k: z.number().int().min(1).max(20).optional().describe("Max tools to return (default 8)"),
      },
    },
    fwd("tool-advisor"),
  );
}
