/**
 * Single-call context assembler tool (CD-ONTO-19).
 * Thin forward to POST /tools/context.pack on ukar-core.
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

/** Number of tools registered by registerContextPackTools. */
export const CONTEXT_PACK_TOOL_COUNT = 1;

/** Registers context.pack on `server`. */
export function registerContextPackTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "context.pack",
    {
      description:
        "Assemble context for a card, symbol, problem, or query in one call. " +
        "Returns objectives, problems, rules, decisions, code, blast radius, and KB lessons within max_tokens.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        card_id: z.string().optional().describe("Target Kanban card ID"),
        symbol: z.string().optional().describe("Target code entity FQN"),
        problem_id: z.string().optional().describe("Target ontology problem ID"),
        query: z.string().optional().describe("Optional search query text"),
        max_tokens: z.number().int().positive().optional().describe("Maximum response token budget"),
        include_blast_radius: z.boolean().optional().describe("Include dependent code entities"),
      },
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.pack", (input ?? {}) as Record<string, unknown>)),
  );
}
