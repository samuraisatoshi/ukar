/**
 * Context Ownership MCP tool definitions — forwards to ukar-core context.ownership-* endpoints.
 *
 * Tools (3):
 *   context.ownership-claim   — claim a bounded context for an agent
 *   context.ownership-release — release a previously claimed context
 *   context.ownership-list    — list all current ownership records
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

/** Number of tools registered by registerContextOwnershipTools. */
export const CONTEXT_OWNERSHIP_TOOL_COUNT = 3;

/** Registers context.ownership-claim/release/list tools on `server`. */
export function registerContextOwnershipTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "context.ownership-claim",
    {
      description:
        "Claim ownership of a bounded context for an agent. Fails if already claimed by another agent unless force=true.",
      inputSchema: z.object({
        context_id: z.string().describe("Stable context ID identifying the bounded context."),
        agent_name: z.string().describe("Identifier of the claiming agent."),
        card_id: z.string().optional().describe("Optional kanban card ID linked to this claim."),
        force: z.boolean().optional().describe("If true, take over an existing claim."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.ownership-claim", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "context.ownership-release",
    {
      description: "Release ownership of a bounded context. Only the claiming agent can release.",
      inputSchema: z.object({
        context_id: z.string().describe("Context ID to release."),
        agent_name: z.string().describe("Agent releasing the context (must be the current owner)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.ownership-release", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "context.ownership-list",
    {
      description: "List all current context ownership records.",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.ownership-list", (input ?? {}) as Record<string, unknown>)),
  );
}
