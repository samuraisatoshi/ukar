/**
 * Agent ADK spawn MCP tool definitions.
 *
 * Tools (2):
 *   agent.spawn-adk      — Spawn an agent with ADK config (model override + profile validation)
 *   agent.spawn-validate — Dry-run validate a spawn request without spawning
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

const MODEL_OVERRIDE_DESC =
  "Optional model override. Allowlist: anthropic/claude-sonnet-4-6, anthropic/claude-opus-4-8, anthropic/claude-haiku-4-5";

/** Number of tools registered by registerAgentSpawnADKTools. */
export const AGENTSPAWNADK_TOOL_COUNT = 2;

/** Registers ADK spawn tools on `server`. */
export function registerAgentSpawnADKTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "agent.spawn-adk",
    {
      description:
        "Spawn an agent instance using ADK (Agent Development Kit) configuration. Validates the profile exists, checks model override against the allowlist, then spawns and returns instance_id + resolved model.",
      inputSchema: {
        agent_id: z.string().min(1).describe("Agent profile ID to spawn"),
        model_override: z.string().optional().describe(MODEL_OVERRIDE_DESC),
      },
    },
    fwd("agent.spawn-adk"),
  );

  server.registerTool(
    "agent.spawn-validate",
    {
      description:
        "Dry-run validate an agent spawn request. Checks: agent_id format, profile existence, model_override allowlist. Returns {valid, agent_id, model, errors} without spawning.",
      inputSchema: {
        agent_id: z.string().optional().describe("Agent profile ID to validate"),
        model_override: z.string().optional().describe(MODEL_OVERRIDE_DESC),
      },
    },
    fwd("agent.spawn-validate"),
  );
}
