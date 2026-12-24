/**
 * Worktree MCP tool definition — forwards POST /tools/worktree.manage to ukar-core.
 *
 * Tools (1):
 *   worktree.manage — provision/release/pruneAll/listActive git worktrees for swarm workers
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

/** Number of tools registered by registerWorktreeTools. */
export const WORKTREE_TOOL_COUNT = 1;

/** Registers the worktree.manage tool on `server`. */
export function registerWorktreeTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "worktree.manage",
    {
      description:
        "Manage git worktrees for swarm worker isolation. Actions: provision (create worktree at .ukar/worktrees/<card_id> on branch ukar/<card_id>) and release (remove worktree, idempotent). Action pruneAll removes all tracked worktrees + dangling ukar/* branches. Action listActive lists all active worktrees.",
      inputSchema: z.object({
        action: z
          .enum(["provision", "release", "pruneAll", "listActive"])
          .describe("Worktree lifecycle action"),
        card_id: z
          .string()
          .optional()
          .describe("Card ID for provision/release (e.g. CD-159)."),
        workspace_id: z
          .string()
          .optional()
          .describe("Workspace ID — resolves repoRoot from workspace registry instead of REPO_ROOT env."),
        session_id: z
          .string()
          .optional()
          .describe("Session ID — used for future session-context resolution."),
      }),

    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(
        await client.callTool(
          "worktree.manage",
          (input ?? {}) as Record<string, unknown>,
        ),
      ),
  );
}
