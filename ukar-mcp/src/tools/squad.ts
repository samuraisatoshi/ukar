/**
 * Squad routing MCP tool definitions.
 *
 * Tools (3):
 *   squad.create — Create a named squad with a roster of agent members
 *   squad.route  — Route a capability request to the matching squad member
 *   squad.status — Get squad definition(s)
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
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

const squadMemberSchema = z.object({
  agent_id: z.string().min(1).describe("Agent profile ID"),
  name: z.string().optional().describe("Human-readable member name"),
  capabilities: z.array(z.string()).describe("Capability tags this member handles"),
});

/** Number of tools registered by registerSquadTools. */
export const SQUAD_TOOL_COUNT = 3;

/** Registers squad routing tools on `server`. */
export function registerSquadTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const fwdGet =
    (tool: string, pick: (input: Record<string, unknown>) => Record<string, string>) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callToolGet(tool, pick((input ?? {}) as Record<string, unknown>)));

  server.registerTool(
    "squad.create",
    {
      description:
        "Create a named squad of agents. Each member specifies an agent_id and the capabilities it handles. Returns the squad with its generated ID.",
      inputSchema: {
        name: z.string().min(1).describe("Squad display name"),
        members: z.array(squadMemberSchema).min(1).describe("Roster of agent members"),
      },
    },
    fwd("squad.create"),
  );

  server.registerTool(
    "squad.route",
    {
      description:
        "Route a capability request to the first squad member that has the required capability. Returns {squad_id, agent_id, capability}.",
      inputSchema: {
        squad_id: z.string().min(1).describe("Squad ID (from squad.create)"),
        capability: z.string().min(1).describe("Required capability to route to"),
      },
    },
    fwd("squad.route"),
  );

  server.registerTool(
    "squad.status",
    {
      description:
        "Get squad definition. Provide squad_id for a specific squad, or omit to list all squads.",
      inputSchema: {
        squad_id: z.string().optional().describe("Squad ID to inspect (omit for all)"),
      },
    },
    fwdGet("squad.status", (input) => {
      const params: Record<string, string> = {};
      if (typeof input.squad_id === "string") params.squad_id = input.squad_id;
      return params;
    }),
  );
}
