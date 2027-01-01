/**
 * Design Decision Record (DDR) MCP tools — reviewable decisions backed by
 * PostgreSQL lifecycle state and executable review policies (#36).
 *
 * Tools (4):
 *   ddr.record — create or update a DDR (content edits on approved/live revert to proposed)
 *   ddr.review — approve, activate, reject, or supersede a DDR
 *   ddr.get    — retrieve one DDR by id
 *   ddr.list   — list DDRs with optional card_id and status filters
 *
 * Policy mutation endpoints (ddr.policy-set) are intentionally NOT exposed via
 * agent MCP tools — executable review policies require human/admin authority.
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

/** Number of tools registered by registerDDRTools. */
export const DDR_TOOL_COUNT = 4;

const REVERSIBILITY = ["reversible", "one_way_door"] as const;
const BLAST_RADIUS = ["local", "module", "cross_domain", "infra"] as const;
const REVIEW_ACTIONS = ["approve", "activate", "reject", "supersede"] as const;
const DDR_STATUSES = ["proposed", "approved", "live", "superseded", "rejected"] as const;

/** Registers Design Decision Record (DDR) tools on `server`. */
export function registerDDRTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "ddr.record",
    {
      description:
        "Create or update a Design Decision Record (DDR). Editing an approved or live DDR reverts it to proposed for re-review. Forced overrides always require human review.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        id: z.string().describe("DDR identifier (for example DDR-001)"),
        card_id: z.string().optional().describe("Linked kanban card identifier"),
        title: z.string().describe("Short decision title"),
        decision: z.string().describe("Chosen decision statement"),
        alternatives_rejected: z.array(z.string()).optional().describe("Rejected alternatives"),
        rationale: z.string().optional().describe("Why this decision was chosen"),
        confidence: z.number().min(0).max(1).optional().describe("Confidence score in [0, 1]"),
        reversibility: z.enum(REVERSIBILITY).optional().describe("reversible or one_way_door"),
        blast_radius: z.enum(BLAST_RADIUS).optional().describe("local, module, cross_domain, or infra"),
        evidence_ref: z.string().optional().describe("Optional external evidence reference (for example Parabok export id)"),
        forced_override: z.boolean().optional().describe("Set true when overriding a gate or Pareto recommendation (always escalates to human_required)"),
      },
    },
    fwd("ddr.record"),
  );

  server.registerTool(
    "ddr.review",
    {
      description:
        "Apply a lifecycle transition to a DDR: approve, activate, reject, or supersede. Author cannot approve own DDR; content hash must match reviewed hash on activation.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        id: z.string().describe("DDR identifier"),
        action: z.enum(REVIEW_ACTIONS).describe("Lifecycle action: approve, activate, reject, or supersede"),
        note: z.string().optional().describe("Optional review rationale or rejection reason"),
        superseded_by: z.string().optional().describe("Replacement DDR identifier when action=supersede"),
      },
    },
    fwd("ddr.review"),
  );

  server.registerTool(
    "ddr.get",
    {
      description: "Retrieve a Design Decision Record (DDR) by id within a workspace.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        id: z.string().describe("DDR identifier"),
      },
    },
    fwd("ddr.get"),
  );

  server.registerTool(
    "ddr.list",
    {
      description: "List Design Decision Records (DDRs) with optional card_id and status filters.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        card_id: z.string().optional().describe("Filter by linked kanban card identifier"),
        status: z.enum(DDR_STATUSES).optional().describe("Filter by lifecycle status"),
      },
    },
    fwd("ddr.list"),
  );
}
