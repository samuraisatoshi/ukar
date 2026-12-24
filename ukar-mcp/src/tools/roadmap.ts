/**
 * Roadmap MCP tool definitions — forwards POST /tools/roadmap.* to ukar-core.
 * Extracted from kanban.ts in EP-070 W2a; registered under the ukar-workspace
 * profile. Zero business logic: each handler is a thin callTool forward.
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

/** Number of roadmap.* tools registered. */
export const ROADMAP_TOOL_COUNT = 13;

/** Registers all roadmap.* tools on `server`. */
export function registerRoadmapTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "roadmap.release-create",
    {
      description: "Create a new release on the roadmap.",
      inputSchema: {
        workspaceId: z.string(),
        title: z.string(),
        version: z.string(),
        description: z.string().optional(),
      },
    },
    fwd("roadmap.release-create"),
  );
  server.registerTool(
    "roadmap.release-get",
    {
      description: "Retrieve a release by id.",
      inputSchema: { id: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.release-get"),
  );
  server.registerTool(
    "roadmap.release-list",
    {
      description: "List all releases for a workspace.",
      inputSchema: { workspaceId: z.string() },
    },
    fwd("roadmap.release-list"),
  );
  server.registerTool(
    "roadmap.release-update",
    {
      description: "Update a release's metadata or status.",
      inputSchema: {
        id: z.string(),
        title: z.string().optional(),
        description: z.string().optional(),
        version: z.string().optional(),
        status: z.string().optional(),
        workspaceId: z.string().optional(),
      },
    },
    fwd("roadmap.release-update"),
  );
  server.registerTool(
    "roadmap.release-delete",
    {
      description: "Delete a release.",
      inputSchema: { id: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.release-delete"),
  );
  server.registerTool(
    "roadmap.item-create",
    {
      description: "Create a roadmap item inside a release.",
      inputSchema: {
        workspaceId: z.string(),
        releaseId: z.string(),
        title: z.string(),
        description: z.string().optional(),
      },
    },
    fwd("roadmap.item-create"),
  );
  server.registerTool(
    "roadmap.item-get",
    {
      description: "Retrieve a roadmap item by id.",
      inputSchema: { id: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.item-get"),
  );
  server.registerTool(
    "roadmap.item-list",
    {
      description: "List all items in a release.",
      inputSchema: { releaseId: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.item-list"),
  );
  server.registerTool(
    "roadmap.item-update",
    {
      description: "Update a roadmap item's title, description, or status.",
      inputSchema: {
        id: z.string(),
        title: z.string().optional(),
        description: z.string().optional(),
        status: z.string().optional(),
        workspaceId: z.string().optional(),
      },
    },
    fwd("roadmap.item-update"),
  );
  server.registerTool(
    "roadmap.item-complete",
    {
      description: "Mark a roadmap item as complete.",
      inputSchema: { id: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.item-complete"),
  );
  server.registerTool(
    "roadmap.item-add-epic",
    {
      description:
        "Associate an epic with a roadmap item. Pass workspaceId explicitly when the session's current directory may not match the item's workspace. This can happen right after you create the item in a different workspace. Relying on the dynamic X-Ukar-Workspace header alone can resolve to the wrong workspace and return a spurious 404.",
      inputSchema: { id: z.string(), epicId: z.string(), workspaceId: z.string().optional() },
    },
    fwd("roadmap.item-add-epic"),
  );
  server.registerTool(
    "roadmap.view",
    {
      description: "Render the full roadmap view for a workspace.",
      inputSchema: { workspaceId: z.string() },
    },
    fwd("roadmap.view"),
  );

  server.registerTool(
    "roadmap.cost-rollup",
    {
      description:
        "Roll up AI token usage and US$ cost across the roadmap: release → item → epic → cards. Each epic is counted once. Returns per-release/item/epic breakdown plus grand totals.",
      inputSchema: { workspaceId: z.string() },
    },
    fwd("roadmap.cost-rollup"),
  );
}

