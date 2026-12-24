/**
 * Recovery Mode MCP tools — session-scoped governance bypass for incident recovery.
 *
 * Tools (3):
 *   recovery-mode.activate   — set governance bypass flag (60-min max TTL)
 *   recovery-mode.deactivate — clear the flag immediately
 *   recovery-mode.status     — check current state and expiry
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

/** Number of tools registered by registerRecoveryModeTools. */
export const RECOVERY_MODE_TOOL_COUNT = 3;

/** Registers all recovery-mode.* tools on `server`. */
export function registerRecoveryModeTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "recovery-mode.activate",
    {
      description:
        "Activate governance bypass for incident recovery. Requires justification. TTL max 60 minutes. Returns {active, expires_at, justification}.",
      inputSchema: {
        justification: z.string().min(1).describe("Required reason for activating recovery mode"),
        duration_minutes: z
          .number()
          .int()
          .min(1)
          .max(60)
          .optional()
          .describe("Duration in minutes (default and max: 60)"),
      },
    },
    fwd("recovery-mode.activate"),
  );

  server.registerTool(
    "recovery-mode.deactivate",
    {
      description: "Deactivate recovery mode immediately. Returns {active: false}.",
      inputSchema: {},
    },
    fwd("recovery-mode.deactivate"),
  );

  server.registerTool(
    "recovery-mode.status",
    {
      description:
        "Check current recovery mode state. Auto-reports expired entries as inactive. Returns {active, expires_at?, justification?}.",
      inputSchema: {},
    },
    async () => toResult(await client.callToolGet("recovery-mode.status")),
  );
}
