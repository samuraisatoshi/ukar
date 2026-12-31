/**
 * Conscious episodic memory control tools backed by optional MANS v0.15+.
 * Thin forward to POST /tools/episodic.precheck and /tools/episodic.quarantine-review.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerEpisodicMemoryTools. */
export const EPISODIC_MEMORY_TOOL_COUNT = 2;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

/** Registers episodic.precheck and episodic.quarantine-review on `server` (ukar-workspace profile). */
export function registerEpisodicMemoryTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "episodic.precheck",
    {
      description:
        "Check risk priors and active antigens before you edit a subsystem. " +
        "The tool changes no file. " +
        "It returns ALLOW, CAUTION, or BLOCK with a risk score and matching antigens. " +
        "If the optional MANS sidecar is off, the tool returns ALLOW with enabled false.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier."),
        topic: z.string().optional().describe("Canonical low-entropy topic slug."),
        action: z.string().optional().describe("Planned change or command summary."),
      },
    },
    async (input: { workspace_id?: string; topic?: string; action?: string }): Promise<CallToolResult> =>
      toResult(await client.callTool("episodic.precheck", input as Record<string, unknown>)),
  );

  server.registerTool(
    "episodic.quarantine-review",
    {
      description:
        "List, promote, or reject quarantined episodic claims. " +
        "Promote moves a claim to observed facts only. " +
        "Reject removes the claim. " +
        "If the optional MANS sidecar is off, the tool returns an empty list with enabled false.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier."),
        op: z.enum(["list", "promote", "reject"]).describe("Action to run on quarantined claims."),
        claim_id: z.number().int().positive().optional().describe("Claim ID required for promote or reject."),
      },
    },
    async (input: { workspace_id?: string; op: "list" | "promote" | "reject"; claim_id?: number }): Promise<CallToolResult> =>
      toResult(await client.callTool("episodic.quarantine-review", input as Record<string, unknown>)),
  );
}
