/**
 * Oracle guide-draft factory MCP tool definitions (EP-106 Wave 3, GF-T04) —
 * forwards to ukar-core's oracle.guide-factory-* endpoints. Separate module
 * from rag_oracle.ts because this is a distinct pipeline (grounding -> LLM
 * draft -> lint -> human review queue), not another oracle-search/reindex
 * variant.
 *
 * Tools (5):
 *   oracle.guide-factory-run      — run the full pipeline for one tool
 *   oracle.guide-factory-batch    — run the pipeline sequentially over a list of tools
 *   oracle.guide-factory-approve  — approve a pending_review item (status only — no indexing)
 *   oracle.guide-factory-reject   — reject a pending_review item with a reason
 *   oracle.guide-factory-list     — list items by status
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

/** Number of tools registered by registerOracleGuideFactoryTools. */
export const RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT = 5;

/** Registers the oracle.guide-factory-* tools on `server`. */
export function registerOracleGuideFactoryTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "oracle.guide-factory-run",
    {
      description:
        "Runs the full oracle guide-draft pipeline (GF-T01/T02/T03) for ONE MCP tool. First, it locates the real Go/TS source of the tool (GroundingCollector). Then it drafts a canonical-format oracle guide anchored to that source via an LLM (DraftGenerator). It lints the draft with the real OracleChunker. It enqueues the draft as pending_review. Returns the created review item ({id, tool_name, markdown, lint_passed, lint_issues, status}). Returns an error (HTTP 422) when the tool has no locatable Go/TS source — no draft is fabricated in that case.",
      inputSchema: z.object({
        tool_name: z.string().describe("Canonical MCP tool name to draft a guide for (e.g. \"tool-advisor\")."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.guide-factory-run", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.guide-factory-batch",
    {
      description:
        "Runs oracle.guide-factory-run SEQUENTIALLY (never concurrently) over a list of tool names, aggregating per-tool success/error instead of failing the whole batch on the first error. Returns {processed, enqueued, errors: [{tool_name, error}]}.",
      inputSchema: z.object({
        tool_names: z.array(z.string()).min(1).describe("Tool names to draft guides for, processed in order."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.guide-factory-batch", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.guide-factory-approve",
    {
      description:
        "Approves a pending_review guide-draft item, transitioning it to approved. This ONLY flips the status. It never writes the guide to docs/oracle-guides/<tool>.md. It never runs oracle.reindex. The hand-off is a deliberate manual follow-up via the existing rag_oracle-index/oracle.reindex tools. Returns an error (HTTP 409) when the item's lint did not pass — a broken-format draft must be regenerated/corrected first, never approved as-is.",
      inputSchema: z.object({
        id: z.string().describe("Review item id (as returned by oracle.guide-factory-run/-batch/-list)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.guide-factory-approve", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.guide-factory-reject",
    {
      description:
        "Rejects a guide-draft review item with a reason, regardless of its lint outcome — a reviewer can reject correct-format content that is simply wrong.",
      inputSchema: z.object({
        id: z.string().describe("Review item id to reject."),
        reason: z.string().optional().describe("Why the draft was rejected."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.guide-factory-reject", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.guide-factory-list",
    {
      description:
        "Lists guide-draft review items by status (default pending_review — the queue a human reviewer checks first). Returns {items: [{id, tool_name, markdown, lint_passed, lint_issues, status, reject_reason}]}.",
      inputSchema: z.object({
        status: z
          .enum(["pending_review", "approved", "rejected"])
          .optional()
          .describe("Status to filter by (default pending_review)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> => {
      const { status } = (input ?? {}) as { status?: string };
      const params: Record<string, string> = {};
      if (status !== undefined) params.status = status;
      return toResult(await client.callToolGet("oracle.guide-factory-list", params));
    },
  );
}
