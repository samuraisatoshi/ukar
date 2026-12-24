/**
 * Context Todo MCP tool definitions — forwards to ukar-core context.todo-* endpoints.
 *
 * Tools (3):
 *   context.todo-add      — create a new todo item in a session
 *   context.todo-complete — mark a todo as done
 *   context.todo-list     — list todos for a workspace (optionally filtered by status)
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

/** Number of tools registered by registerContextTodoTools. */
export const CONTEXT_TODO_TOOL_COUNT = 3;

/** Registers context.todo-add, context.todo-complete, context.todo-list on `server`. */
export function registerContextTodoTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "context.todo-add",
    {
      description:
        "Add a new todo action item to the current context session. " +
        "Priority 1 (highest) to 5 (lowest), defaults to 3.",
      inputSchema: z.object({
        workspace_id: z.string().describe("Workspace ID."),
        session_id: z.string().optional().describe("Session ID (optional)."),
        content: z.string().describe("Todo action item text."),
        priority: z.number().int().min(1).max(5).optional().describe("Priority 1–5 (default 3)."),
        tags: z.array(z.string()).optional().describe("Optional tags."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.todo-add", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "context.todo-complete",
    {
      description: "Mark a todo item as done by its ID.",
      inputSchema: z.object({
        id: z.string().describe("Todo ID to mark as done."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.todo-complete", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "context.todo-list",
    {
      description:
        "List todo items for a workspace. " +
        "status filter: 'open' (default), 'done', or omit for all.",
      inputSchema: z.object({
        workspace_id: z.string().describe("Workspace ID."),
        status: z.enum(["open", "done"]).optional().describe("Filter by status (omit for all)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.todo-list", (input ?? {}) as Record<string, unknown>)),
  );
}
