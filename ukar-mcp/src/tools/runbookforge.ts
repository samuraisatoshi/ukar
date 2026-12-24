/**
 * Runbookforge Candidate MCP tool definitions — forwards
 * POST /tools/runbookforge.candidate-* to ukar-core (EP-RUNBOOK-AUTOCAPTURE).
 *
 * Schemas mirror the request DTOs in
 * internal/infra/httpapi/runbookforge/handlers.go. Zero business logic: each
 * handler is a thin callTool forward. workspace_id is optional — ukar-core
 * resolves it from the X-Ukar-Workspace header or the boot workspace when omitted.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerRunbookforgeTools. */
export const RUNBOOKFORGE_TOOL_COUNT = 5;

const candidateStatusEnum = z.enum(["draft", "promoted", "rejected"]);

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers all runbookforge candidate tools on `server`. */
export function registerRunbookforgeTools(
  server: McpServer,
  client: CoreClient,
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "runbookforge.candidate-list",
    {
      description:
        "List captured ad-hoc-op runbook candidates, optionally filtered by " +
        "status (draft/promoted/rejected). Omit status to list all.",
      inputSchema: {
        workspace_id: z.string().optional(),
        status: candidateStatusEnum.optional(),
      },
    },
    fwd("runbookforge.candidate-list"),
  );

  server.registerTool(
    "runbookforge.candidate-get",
    {
      description: "Get one runbook candidate by ID.",
      inputSchema: {
        workspace_id: z.string().optional(),
        candidate_id: z.string(),
      },
    },
    fwd("runbookforge.candidate-get"),
  );

  server.registerTool(
    "runbookforge.candidate-promote",
    {
      description:
        "Promote a runbook candidate into a workspace-reusable UKAR runbook via " +
        "runbook.register. Requires by_human=true explicitly — the service always " +
        "re-reads the candidate from the Store (ReuseCount>=2 && Status==draft) " +
        "before registering. No code path registers a runbook without this " +
        "explicit human call; never invoke it without genuine human confirmation. " +
        "The registered runbook's step carries the secret-free op skeleton. " +
        "It runs under the human's local shell. Review and parametrize placeholders " +
        "(<ADDR>, <N>, <STR>, <V>, <TOK>) before running it.",
      inputSchema: {
        workspace_id: z.string().optional(),
        candidate_id: z.string(),
        by_human: z.boolean(),
      },
    },
    fwd("runbookforge.candidate-promote"),
  );

  server.registerTool(
    "runbookforge.candidate-reject",
    {
      description: "Reject a runbook candidate (status transition only, no side-effects).",
      inputSchema: {
        workspace_id: z.string().optional(),
        candidate_id: z.string(),
      },
    },
    fwd("runbookforge.candidate-reject"),
  );

  server.registerTool(
    "runbookforge.discover",
    {
      description:
        "Before running an ad-hoc op, discover whether a promoted runbook already " +
        "covers it. Returns existing runbooks whose captured op skeleton is most " +
        "similar to intended_op. The query is normalized to the same secret-free " +
        "skeleton, so it matches across volatile hosts/ports/args. Prefer reusing " +
        "a high-scoring hit over re-running an inline program.",
      inputSchema: {
        workspace_id: z.string().optional(),
        intended_op: z.string(),
        k: z.number().int().positive().optional(),
      },
    },
    fwd("runbookforge.discover"),
  );
}
