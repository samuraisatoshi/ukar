/**
 * Workspace Reset MCP tools — two-phase destructive reset with ADO backup.
 *
 * Tools (2):
 *   workspace.reset-with-backup — push ADO backup branch, return 5-min reset_token
 *   workspace.reset-complete    — validate token, dry-run or hard-reset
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

/** Number of tools registered by registerWorkspaceResetTools. */
export const WORKSPACE_RESET_TOOL_COUNT = 2;

/** Registers workspace reset tools on `server`. */
export function registerWorkspaceResetTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "workspace.reset-with-backup",
    {
      description:
        "Phase 1: Push an ADO backup branch and return a reset_token valid for 5 minutes. DESTRUCTIVE — phase 2 will hard-reset the workspace. Returns {backup_branch, reset_token, expires_at}.",
      inputSchema: {
        workspace_root: z.string().min(1).describe("Absolute path to the workspace root to back up"),
        message: z.string().optional().describe("Optional context message stored with the token"),
      },
    },
    fwd("workspace.reset-with-backup"),
  );

  server.registerTool(
    "workspace.reset-complete",
    {
      description:
        "Phase 2: Validate reset_token and hard-reset the workspace. Use dry_run=true to preview without executing. Token expires after 5 minutes. Returns {reset, workspace_root}.",
      inputSchema: {
        reset_token: z.string().min(1).describe("Token returned by workspace.reset-with-backup"),
        workspace_root: z.string().min(1).describe("Workspace root to reset (must match backup)"),
        dry_run: z.boolean().optional().describe("Preview the reset without executing (default false)"),
      },
    },
    fwd("workspace.reset-complete"),
  );
}
