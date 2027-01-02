/**
 * Org-Chart Roles, Claim-First Gate, and Single-Writer Lander MCP tools (EP-ORG-CHART-LANDER-01).
 *
 * Tools (6):
 *   swarm.claim       — reserve exclusive claim-first ownership of a card
 *   swarm.release     — release a card claim (owner or admin)
 *   swarm.land-submit — queue a card branch for serialized landing to main
 *   swarm.land-claim  — acquire the oldest queued landing (lander role only)
 *   swarm.land-finish — mark a verifying landing landed or rejected (gates enforced)
 *   swarm.land-status — list landing queue items for a workspace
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

/** Number of tools registered by registerOrgLanderTools. */
export const ORG_LANDER_TOOL_COUNT = 7;

const ORG_ROLES = ["backlog", "research", "formalizer", "executor", "perf_demon", "lander"] as const;
const LAND_ACTIONS = ["land", "reject"] as const;
const LAND_STATUSES = ["queued", "verifying", "landed", "rejected"] as const;

/** Registers Org-Chart claim-first and single-writer Lander tools on `server`. */
export function registerOrgLanderTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "swarm.claim",
    {
      description:
        "Claim exclusive ownership of a card before editing code. Fails with HTTP 409 if another actor holds an active claim.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        card_id: z.string().describe("Kanban card identifier"),
        actor: z.string().optional().describe("Claiming actor or worker identifier"),
        org_role: z.enum(ORG_ROLES).optional().describe("Org-chart role (default executor)"),
        ttl_minutes: z.number().int().positive().max(1440).optional().describe("Claim TTL in minutes (default 30, max 1440)"),
      },
    },
    fwd("swarm.claim"),
  );

  server.registerTool(
    "swarm.release",
    {
      description:
        "Release a card claim. Non-admin actors may only release their own claim.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        card_id: z.string().describe("Kanban card identifier"),
        actor: z.string().optional().describe("Actor identifier"),
      },
    },
    fwd("swarm.release"),
  );

  server.registerTool(
    "swarm.land-submit",
    {
      description:
        "Queue a card branch for serialized landing onto main by the Lander role.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        card_id: z.string().describe("Kanban card identifier"),
        source_branch: z.string().describe("Feature branch to land"),
        target_branch: z.string().optional().describe("Target branch (default main)"),
        requested_by: z.string().optional().describe("Requesting actor identifier"),
        claimed_role: z.enum(ORG_ROLES).optional().describe("Role that produced the branch"),
      },
    },
    fwd("swarm.land-submit"),
  );

  server.registerTool(
    "swarm.land-claim",
    {
      description:
        "Acquire the oldest queued landing under the single-writer verifying lock. Only the lander role is permitted.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        target_branch: z.string().optional().describe("Target branch (default main)"),
        lander_id: z.string().optional().describe("Lander worker identifier"),
        actor_role: z.enum(ORG_ROLES).describe("Caller org role (must be lander)"),
      },
    },
    fwd("swarm.land-claim"),
  );

  server.registerTool(
    "swarm.land-finish",
    {
      description:
        "Mark a verifying landing as landed or rejected. Landing fails closed unless all gates pass and perf_demon includes measured_benchmark=true.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        landing_id: z.string().describe("Landing queue request identifier"),
        lander_id: z.string().optional().describe("Lander worker identifier"),
        actor_role: z.enum(ORG_ROLES).describe("Caller org role (must be lander)"),
        action: z.enum(LAND_ACTIONS).describe("land or reject"),
        gates: z
          .object({
            integrated: z.boolean(),
            review_pass: z.boolean(),
            edges_clean: z.boolean(),
            formal_clean: z.boolean(),
            measured_benchmark: z.boolean().optional(),
            evidence_ref: z.string().optional(),
          })
          .optional()
          .describe("Automated gate verification summary"),
        reason: z.string().optional().describe("Mandatory rationale when action=reject"),
      },
    },
    fwd("swarm.land-finish"),
  );

  server.registerTool(
    "swarm.land-status",
    {
      description:
        "List landing queue requests for a workspace with optional target_branch and status filters.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        target_branch: z.string().optional().describe("Filter by target branch"),
        status: z.enum(LAND_STATUSES).optional().describe("Filter by landing status"),
      },
    },
    fwd("swarm.land-status"),
  );

  server.registerTool(
    "swarm.claims-list",
    {
      description: "List active unexpired card claims for a workspace.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
      },
    },
    fwd("swarm.claims-list"),
  );
}
