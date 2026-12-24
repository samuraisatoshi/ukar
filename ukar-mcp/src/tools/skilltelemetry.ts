/**
 * SkillTelemetry MCP tool definitions — forwards to ukar-core skilltelemetry.*
 * endpoints (EP-SKILL-USAGE-FEEDBACK / CD-SKILLTELEMETRY-MCP-REPORT).
 *
 * Tools (2):
 *   skilltelemetry.record-invocation — record a skill invocation
 *                                       (Outcome starts Unknown; resolved
 *                                       later by the domain hooks on
 *                                       card/cardtask lifecycle events).
 *   skilltelemetry.efficacy-report   — aggregate invocation outcomes by
 *                                       skill_name over a time window.
 *
 * Write-side note: for Claude Code, skilltelemetry.record-invocation is
 * called by a client-side hook (scripts/hooks/ukar-skill-telemetry.js) that
 * detects a `<command-name>` in the prompt. Hosts without hook support have
 * no equivalent — their commands MUST call this tool as the first step of
 * their own body instead (documented fallback, not implemented here).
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

/** Number of tools registered by registerSkillTelemetryTools. */
export const SKILLTELEMETRY_TOOL_COUNT = 2;

/** Registers skilltelemetry.record-invocation, skilltelemetry.efficacy-report on `server`. */
export function registerSkillTelemetryTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "skilltelemetry.record-invocation",
    {
      description:
        "Record a skill invocation for usage-feedback telemetry. Outcome starts " +
        "'unknown' and is settled later by domain hooks when the associated " +
        "card/cardtask resolves (success on criterion met, failure on validation " +
        "rejection). card_id/card_task_id are optional — an invocation with " +
        "neither legitimately stays 'unknown' forever.",
      inputSchema: z.object({
        workspace_id: z.string().describe("Workspace ID."),
        skill_name: z.string().describe("Skill/command name being invoked."),
        card_id: z.string().optional().describe("Associated card ID, if any."),
        card_task_id: z.string().optional().describe("Associated cardtask ID, if any."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("skilltelemetry.record-invocation", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "skilltelemetry.efficacy-report",
    {
      description:
        "Aggregate skill-invocation outcomes by skill_name within a time window. " +
        "It returns total, success, failure counts and success_rate (success / (success + " +
        "failure)). Invocations still 'unknown' count toward total but are excluded " +
        "from that denominator. Window: since/until (RFC3339) take precedence; " +
        "otherwise window_days counts back from now; default 30 days.",
      inputSchema: z.object({
        workspace_id: z.string().describe("Workspace ID."),
        since: z.string().optional().describe("Window start, RFC3339 (optional)."),
        until: z.string().optional().describe("Window end, RFC3339 (optional; default now)."),
        window_days: z.number().int().positive().optional().describe(
          "Convenience alternative to since: trailing N days (default 30).",
        ),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("skilltelemetry.efficacy-report", (input ?? {}) as Record<string, unknown>)),
  );
}
