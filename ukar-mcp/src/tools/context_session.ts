/**
 * Context session MCP tool definitions — forwards POST/GET /tools/context.*
 * to ukar-core. Extracted from kanban.ts in EP-070 W2b; registered under the
 * ukar-workspace profile. Zero business logic: each handler is a thin forward.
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

/** Number of context.* session tools registered. */
export const CONTEXT_SESSION_TOOL_COUNT = 10;

/** Registers all context.* session tools on `server`. */
export function registerContextSessionTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // Helper for GET endpoints — passes params as query string.
  const fwdGet =
    (tool: string) =>
    async (input: Record<string, string | undefined>): Promise<CallToolResult> => {
      const params: Record<string, string> = {};
      for (const [k, v] of Object.entries(input)) {
        if (v !== undefined) params[k] = v;
      }
      return toResult(await client.callToolGet(tool, params));
    };

  server.registerTool(
    "context.session-start",
    {
      description: "Start a new context session for a workspace.",
      inputSchema: {
        workspaceId: z.string(),
        purpose: z.string(),
        agentName: z.string().optional(),
        sessionType: z.string().optional(),
        whereBinding: z.string().optional(),
      },
    },
    fwd("context.session-start"),
  );
  server.registerTool(
    "context.session-finish",
    {
      description: "Finish and archive a context session.",
      inputSchema: {
        sessionId: z.string(),
        summary: z.string().optional(),
        workspace_id: z.string().optional().describe("Target workspace ID"),
      },
    },
    fwd("context.session-finish"),
  );
  server.registerTool(
    "context.session-list",
    {
      description: "List context sessions for a workspace.",
      inputSchema: { workspaceId: z.string() },
    },
    async (input: { workspaceId: string }) =>
      toResult(await client.callToolGet("context.session-list", { workspaceId: input.workspaceId })),
  );
  server.registerTool(
    "context.checkpoint",
    {
      description: "Save a mid-session checkpoint with current state.",
      inputSchema: {
        sessionId: z.string(),
        content: z.string(),
        currentAction: z.string().optional(),
        planState: z.string().optional(),
        workspace_id: z.string().optional().describe("Target workspace ID"),
      },
    },
    fwd("context.checkpoint"),
  );
  server.registerTool(
    "context.checkpoint-list",
    {
      description: "List checkpoints for a context session, ordered by sequence.",
      inputSchema: {
        session_id: z.string(),
        workspace_id: z.string().optional().describe("Target workspace ID"),
      },
    },
    fwd("context.checkpoint-list"),
  );
  server.registerTool(
    "context.note-add",
    {
      description: "Add a note to a workspace context session.",
      inputSchema: {
        workspaceId: z.string(),
        sessionId: z.string().optional(),
        content: z.string(),
        type: z.string().optional(),
        tags: z.array(z.string()).optional(),
      },
    },
    fwd("context.note-add"),
  );
  server.registerTool(
    "context.search",
    {
      description: "Search notes and context for a workspace.",
      inputSchema: {
        workspaceId: z.string(),
        q: z.string(),
        noteType: z.string().optional(),
        tags: z.string().optional(),
      },
    },
    fwdGet("context.search"),
  );
  server.registerTool(
    "context.decision-trail-report",
    {
      description: "Project a context session, its notes, and its checkpoints into spreadsheet-safe TSV.",
      inputSchema: {
        workspaceId: z.string().optional(),
        sessionId: z.string().optional(),
      },
    },
    fwd("context.decision-trail-report"),
  );
  server.registerTool(
    "context.failed-attempt-record",
    {
      description: "Record a failed attempt for a card or session and detect repeated failure loops.",
      inputSchema: {
        workspace_id: z.string(),
        approach: z.string(),
        error_summary: z.string(),
        session_id: z.string().optional(),
        card_id: z.string().optional(),
        task_id: z.string().optional(),
        premise_id: z.string().optional(),
      },
    },
    fwd("context.failed-attempt-record"),
  );
  server.registerTool(
    "context.compact-resume",
    {
      description: "Build a compact post-compaction resume packet capped at 400 tokens with dead-end attempts.",
      inputSchema: {
        workspace_id: z.string(),
        session_id: z.string().optional(),
        card_id: z.string().optional(),
        task_id: z.string().optional(),
        max_tokens: z.number().int().positive().max(400).optional(),
      },
    },
    fwd("context.compact-resume"),
  );
}

