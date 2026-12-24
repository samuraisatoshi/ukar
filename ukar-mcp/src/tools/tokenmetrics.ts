/**
 * Token Metrics MCP tool definitions — forwards POST /token-metrics/* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/tokenmetrics.go.
 * Zero business logic: each handler is a thin callTool forward.
 *
 * Tools (7):
 *   token.record        — Record a token usage event
 *   token.history       — Get usage history with filters
 *   token.agent-report  — Agent-level usage report
 *   token.card-report   — Card-level usage report
 *   token.epic-report   — Epic-level usage + cost report (cards resolved via kanban)
 *   token.sprint-report — Sprint-level usage report
 *   token.summary       — Workspace usage summary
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

/** Number of tools registered by registerTokenMetricsTools. */
export const TOKEN_METRICS_TOOL_COUNT = 7;

/** Registers all token.* tools on `server`. */
export function registerTokenMetricsTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(name, { description, inputSchema }, fwd(name));
  };

  tool(
    "token.record",
    "Record an LLM token usage event. Captures agent, model, card/sprint context, and input/output token counts.",
    {
      requestId: z.string().optional().describe("Idempotency key (e.g. the LLM api_request id). When provided, re-delivered or shared-id events are deduped at the persistence boundary (CD-670)."),
      agentId: z.string().describe("Agent identifier (e.g. 'dev-agent', 'review-agent')"),
      model: z.string().describe("Model identifier (e.g. 'claude-sonnet-4-6')"),
      inputTokens: z.number().int().min(0).describe("Number of input tokens consumed"),
      outputTokens: z.number().int().min(0).describe("Number of output tokens generated"),
      cardId: z.string().optional().describe("Optional kanban card ID (e.g. 'CD-142')"),
      sprintId: z.string().optional().describe("Optional sprint ID"),
    },
  );

  tool(
    "token.history",
    "Get token usage history with optional filters for agent, card, or sprint. Returns records ordered by timestamp descending.",
    {
      agentId: z.string().optional().describe("Filter by agent identifier"),
      cardId: z.string().optional().describe("Filter by kanban card ID"),
      sprintId: z.string().optional().describe("Filter by sprint ID"),
      limit: z.number().int().min(1).max(500).optional().describe("Max records to return (default 50, max 500)"),
    },
  );

  tool(
    "token.agent-report",
    "Generate a per-agent token usage report showing total input/output tokens and record count. Optionally scoped to a sprint.",
    {
      agentId: z.string().optional().describe("Filter to a specific agent"),
      sprintId: z.string().optional().describe("Scope report to a sprint"),
    },
  );

  tool(
    "token.card-report",
    "Generate a per-card token usage report showing total tokens and record count across all agents that worked on each card.",
    {
      cardId: z.string().optional().describe("Filter to a specific card ID"),
    },
  );

  tool(
    "token.epic-report",
    "Generate a per-epic token usage report: aggregates tokens and US$ cost across all cards of an epic (cards resolved via kanban). Returns epic totals plus a per-card breakdown.",
    {
      epicId: z.string().describe("Epic ID to aggregate (e.g. 'EP-073')"),
    },
  );

  tool(
    "token.sprint-report",
    "Generate a per-sprint token usage report showing total tokens, agent count, card count, and record count.",
    {
      sprintId: z.string().optional().describe("Filter to a specific sprint ID"),
    },
  );

  tool(
    "token.summary",
    "Get workspace-wide token usage summary: total tokens, record count, unique agents, cards, and sprints.",
    {},
  );
}
