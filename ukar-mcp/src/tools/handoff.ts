/**
 * Handoff MCP tool definitions — forwards POST /tools/handoff.* to ukar-core.
 *
 * Tools (3):
 *   handoff.generate      — Generate a session handoff document
 *   handoff.resume        — Resume from an existing handoff document by id
 *   handoff.resume-latest — Resume the most recent handoff for a workspace (no id)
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

/** Number of tools registered by registerHandoffTools. */
export const HANDOFF_TOOL_COUNT = 3;

/** Registers all handoff.* tools on `server`. */
export function registerHandoffTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "handoff.generate",
    {
      description:
        "Generate a session handoff document. When collect_state=true, auto-collects git log and prepends a Collected State section. Returns {id, path, collected?}.",
      inputSchema: {
        session_id: z.string().min(1).describe("Identifier of the current session"),
        content: z.string().min(1).describe("Markdown content summarising the session state, decisions, and next steps"),
        collect_state: z.boolean().optional().describe("When true, auto-collects git log and appends to content"),
        workspace_root: z.string().optional().describe("Workspace root for git log collection (required when collect_state=true)"),
        workspace_id: z.string().optional().describe("Target workspace ID"),
      },
    },
    fwd("handoff.generate"),
  );

  server.registerTool(
    "handoff.resume",
    {
      description:
        "Resume from an existing handoff document. Returns the full content of the handoff so the agent can restore context from a previous session.",
      inputSchema: {
        id: z.string().min(1).describe("Handoff document ID returned by handoff.generate"),
        workspace_id: z.string().optional().describe("Target workspace ID"),
      },
    },
    fwd("handoff.resume"),
  );

  server.registerTool(
    "handoff.resume-latest",
    {
      description:
        "Resume the most recent handoff for a workspace without knowing its id. Resolves the durable last-handoff pointer (directory-scan fallback) and returns the full content. Use this to restore context in a fresh session after a memory clear. workspace_id is optional — defaults to the session's bound workspace (X-Ukar-Workspace).",
      inputSchema: {
        workspace_id: z
          .string()
          .optional()
          .describe("Workspace to resume. Omit to use the session's bound workspace."),
      },
    },
    fwd("handoff.resume-latest"),
  );
}
