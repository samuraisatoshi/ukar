/**
 * SideTask MCP tools — operational decision logs and standalone system tasks.
 *
 * Tools (4):
 *   sidetask-create — record a decision or plan a standalone operational task
 *   sidetask-close  — close with actual_outcome + optional failure_analysis
 *   sidetask-list   — query by status / category / parent_card / sprint / session
 *   sidetask-get    — retrieve full record by id
 *
 * Two patterns:
 *   Decision log: created AFTER a decision during card work (all fields required).
 *   System task:  standalone infra/ops work outside kanban (decision optional for
 *                 category=operational — e.g. RAG reindex, domain map reset).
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

/** Number of tools registered by registerSideTaskTools. */
export const SIDETASK_TOOL_COUNT = 4;

const CATEGORIES = ["governance", "merge", "config", "debug", "memory", "operational"] as const;
const CLOSE_STATUSES = ["done", "abandoned", "failed"] as const;

/** Registers SideTask operational decision-log tools on `server`. */
export function registerSideTaskTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "sidetask-create",
    {
      description:
        "Record an operational decision or plan a standalone system task.\n\n" +
        "Decision log (during card work): set decision to WHAT was chosen — all fields required.\n" +
        "System task (standalone ops, no card needed): category=operational — decision is optional.\n\n" +
        "Examples of system tasks: RAG reindex, domain map reset, DB migration run.\n" +
        "The server rejects titles that look like product deliverables — use a kanban card instead.",
      inputSchema: {
        title:            z.string().describe("Short description of the decision or situation"),
        category:         z.enum(CATEGORIES).optional().describe("Category (default: operational)"),
        reason:           z.string().describe("WHY this situation arose or why the task is needed"),
        decision:         z.string().optional().describe("WHAT was decided — optional for category=operational"),
        action:           z.string().describe("HOW it will be executed (tools, commands, approach)"),
        expected_outcome: z.string().describe("WHAT is expected to happen"),
        parent_card:      z.string().optional().describe("Kanban card that originated this (e.g. CD-341)"),
        epic_id:          z.string().optional().describe("Epic context (e.g. EP-044)"),
        sprint_id:        z.string().optional().describe("Active sprint (e.g. SP-034)"),
        session_id:       z.string().optional().describe("Session identifier for context restore"),
      },
    },
    fwd("sidetask-create"),
  );

  server.registerTool(
    "sidetask-close",
    {
      description:
        "Close a side task by providing the actual outcome. " +
        "actual_outcome is required — a side task closed without it provides no knowledge-base value. " +
        "status defaults to 'done'; use 'abandoned' or 'failed' when appropriate. " +
        "When status=failed, provide failure_analysis with the root cause and learning.",
      inputSchema: {
        id:               z.string().describe("Side task ID (e.g. ST-0001)"),
        actual_outcome:   z.string().describe("WHAT actually happened — required, cannot be empty"),
        status:           z.enum(CLOSE_STATUSES).optional().describe("Outcome status (default: done)"),
        failure_analysis: z.string().optional().describe("Root cause and learning — recommended when status=failed"),
      },
    },
    fwd("sidetask-close"),
  );

  server.registerTool(
    "sidetask-list",
    {
      description:
        "List side tasks with optional filters. " +
        "Use category='operational' to list standalone system tasks. " +
        "Use status='open' to find in-progress tasks for context restore. " +
        "All filters are optional — omit for all records.",
      inputSchema: {
        status:      z.enum(["open", ...CLOSE_STATUSES]).optional().describe("Filter by status"),
        category:    z.enum(CATEGORIES).optional().describe("Filter by category (e.g. 'operational' for system tasks)"),
        parent_card: z.string().optional().describe("Filter by originating kanban card"),
        sprint_id:   z.string().optional().describe("Filter by sprint"),
        session_id:  z.string().optional().describe("Filter by session"),
      },
    },
    fwd("sidetask-list"),
  );

  server.registerTool(
    "sidetask-get",
    {
      description: "Retrieve the full record of a side task by ID.",
      inputSchema: {
        id: z.string().describe("Side task ID (e.g. ST-0001)"),
      },
    },
    fwd("sidetask-get"),
  );
}
