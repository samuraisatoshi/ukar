/**
 * Skillforge Candidate MCP tool definitions — forwards
 * POST /tools/skillforge.candidate-* to ukar-core (EP-SKILL-AUTOCREATE).
 *
 * Schemas mirror the request DTOs defined in
 * internal/infra/httpapi/skillforge/handlers.go. Zero business logic: each
 * handler is a thin callTool forward.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerSkillforgeTools. */
export const SKILLFORGE_TOOL_COUNT = 4;

const candidateStatusEnum = z.enum(["draft", "promoted", "rejected"]);

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers all skillforge candidate tools on `server`. */
export function registerSkillforgeTools(
  server: McpServer,
  client: CoreClient,
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "skillforge.candidate-list",
    {
      description:
        "List skill candidates, optionally filtered by status " +
        "(draft/promoted/rejected). Omit status to list all.",
      inputSchema: {
        status: candidateStatusEnum.optional(),
      },
    },
    fwd("skillforge.candidate-list"),
  );

  server.registerTool(
    "skillforge.candidate-get",
    {
      description: "Get one skill candidate by ID.",
      inputSchema: {
        candidate_id: z.string(),
      },
    },
    fwd("skillforge.candidate-get"),
  );

  server.registerTool(
    "skillforge.candidate-promote",
    {
      description:
        "Promote a skill candidate from staging to the live command " +
        "paths (.ukar/commands/global/<slug>.md + .claude/commands/<slug>.md). " +
        "Requires by_human=true explicitly. The service always re-reads the " +
        "candidate from the Store (ReuseCount>=2 && Status==draft). The service rejects " +
        "the promotion if a live file already exists at that slug, regardless of any staging " +
        "file or note. Never call this without genuine human confirmation.",
      inputSchema: {
        candidate_id: z.string(),
        by_human: z.boolean(),
      },
    },
    fwd("skillforge.candidate-promote"),
  );

  server.registerTool(
    "skillforge.candidate-reject",
    {
      description: "Reject a skill candidate (status transition only, no file I/O).",
      inputSchema: {
        candidate_id: z.string(),
      },
    },
    fwd("skillforge.candidate-reject"),
  );
}
