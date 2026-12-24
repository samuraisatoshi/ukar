/**
 * Workspace Tips MCP tool definitions — forwards POST /tools/workspace.tip-*
 * to ukar-core (CD-411).
 *
 * Schemas mirror the request DTOs defined in internal/infra/httpapi/tip.go.
 * Zero business logic: each handler is a thin callTool forward.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerWorkspaceTipTools. */
export const WORKSPACE_TIPS_TOOL_COUNT = 7;

const categoryEnum = z
  .enum(["functional", "decisional", "operational"])
  .optional();

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers all workspace tip tools on `server`. */
export function registerWorkspaceTipTools(
  server: McpServer,
  client: CoreClient,
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "workspace.tip-add",
    {
      description:
        "Add a knowledge tip to the workspace. Returns id, content_hash, and created_at.",
      inputSchema: {
        workspace_id: z.string(),
        content: z.string(),
        category: categoryEnum,
      },
    },
    fwd("workspace.tip-add"),
  );

  server.registerTool(
    "workspace.tip-update",
    {
      description:
        "Edit a tip's content/category in place by tip_id, preserving its id and created_at (CD-KB-TIP-CRUD) — use instead of delete-then-add, which mints a new id. Re-indexes the tip for semantic search. Returns 404 if tip_id is unknown, 409 if the new content duplicates another tip in the workspace.",
      inputSchema: {
        workspace_id: z.string(),
        tip_id: z.string(),
        content: z.string(),
        category: categoryEnum,
      },
    },
    fwd("workspace.tip-update"),
  );

  server.registerTool(
    "workspace.tip-list",
    {
      description:
        "List all tips for a workspace, optionally filtered by category.",
      inputSchema: {
        workspace_id: z.string(),
        category: categoryEnum,
      },
    },
    fwd("workspace.tip-list"),
  );

  server.registerTool(
    "workspace.tip-delete",
    {
      description: "Delete a tip by its ID.",
      inputSchema: {
        tip_id: z.string(),
      },
    },
    fwd("workspace.tip-delete"),
  );

  server.registerTool(
    "workspace.tip-search",
    {
      description:
        "Semantic search over workspace tips. Returns the top-k most relevant tips.",
      inputSchema: {
        workspace_id: z.string(),
        query: z.string(),
        k: z.number().int().optional(),
      },
    },
    fwd("workspace.tip-search"),
  );

  server.registerTool(
    "workspace.tip-session-load",
    {
      description:
        "Load the top-k relevant tips for the current workspace as a Markdown context block.",
      inputSchema: {
        workspace_id: z.string(),
        k: z.number().int().optional(),
      },
    },
    fwd("workspace.tip-session-load"),
  );

  server.registerTool(
    "workspace.tip-bulk-load",
    {
      description:
        "Bulk-add multiple tips to a workspace. Returns counts of added and skipped (duplicate) tips.",
      inputSchema: {
        workspace_id: z.string(),
        tips: z.array(
          z.object({
            content: z.string(),
            category: categoryEnum,
          }),
        ),
      },
    },
    fwd("workspace.tip-bulk-load"),
  );
}
