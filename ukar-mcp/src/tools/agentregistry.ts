/**
 * Agent registry MCP tool definitions — forwards to ukar-core agent registry endpoints.
 *
 * Tools (6):
 *   agent.register    — Register a new agent profile
 *   agent.update      — Update an existing agent profile
 *   agent.activate    — Activate an agent profile (draft/inactive → active)
 *   agent.deactivate  — Deactivate an agent profile
 *   agent.list        — List agent profiles with optional filters
 *   agent.profile     — Get full agent profile including system prompt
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

/** Number of tools registered by registerAgentRegistryTools. */
export const AGENTREGISTRY_TOOL_COUNT = 6;

/** Registers all agent registry tools on `server`. */
export function registerAgentRegistryTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const fwdGet =
    (tool: string, pick: (input: Record<string, unknown>) => Record<string, string>) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callToolGet(tool, pick((input ?? {}) as Record<string, unknown>)));

  server.registerTool(
    "agent.register",
    {
      description:
        "Register a new agent profile in the registry. Role must be one of: orchestrator, specialist, reviewer, tester, documenter, security_auditor, architect, devops.",
      inputSchema: {
        id: z.string().min(2).max(64).describe("Unique agent ID (lowercase alphanumeric + hyphens)"),
        displayName: z.string().optional().describe("Human-readable name"),
        role: z.string().optional().describe("Agent role"),
        systemPrompt: z.string().max(10000).optional().describe("System prompt (≤10 000 bytes)"),
        modelPrimary: z.string().optional().describe("Primary model identifier"),
        capabilities: z.array(z.string()).max(20).optional().describe("Capability tags (≤20)"),
        allowedTools: z.array(z.string()).optional().describe("Tool glob patterns from allowlist"),
      },
    },
    fwd("agent.register"),
  );

  server.registerTool(
    "agent.update",
    {
      description: "Update an existing agent profile. Immutable built-in profiles cannot be modified.",
      inputSchema: {
        id: z.string().min(2).max(64).describe("Agent ID to update"),
        displayName: z.string().optional(),
        role: z.string().optional(),
        systemPrompt: z.string().max(10000).optional(),
        modelPrimary: z.string().optional(),
        capabilities: z.array(z.string()).max(20).optional(),
        allowedTools: z.array(z.string()).optional(),
      },
    },
    fwd("agent.update"),
  );

  server.registerTool(
    "agent.activate",
    {
      description: "Activate an agent profile (draft/inactive → active), making it eligible for task.submit. Built-in profiles cannot be mutated.",
      inputSchema: {
        id: z.string().min(1).describe("Agent ID to activate"),
      },
    },
    fwd("agent.activate"),
  );

  server.registerTool(
    "agent.deactivate",
    {
      description: "Deactivate an agent profile. Built-in profiles cannot be deactivated.",
      inputSchema: {
        id: z.string().min(1).describe("Agent ID to deactivate"),
      },
    },
    fwd("agent.deactivate"),
  );

  server.registerTool(
    "agent.list",
    {
      description:
        "List registered agent profiles. Optionally filter by capability, status (draft/active/inactive), or role.",
      inputSchema: {
        capability: z.string().optional().describe("Filter by capability tag"),
        status: z.string().optional().describe("Filter by status: draft | active | inactive"),
        role: z.string().optional().describe("Filter by role"),
      },
    },
    fwdGet("agent.list", (input) => {
      const params: Record<string, string> = {};
      if (typeof input.capability === "string") params.capability = input.capability;
      else if (typeof input.status === "string") params.status = input.status;
      else if (typeof input.role === "string") params.role = input.role;
      return params;
    }),
  );

  server.registerTool(
    "agent.profile",
    {
      description: "Get a full agent profile including system prompt (omitted in agent.list).",
      inputSchema: {
        id: z.string().min(1).describe("Agent ID"),
      },
    },
    fwdGet("agent.profile", (input) => ({
      id: typeof input.id === "string" ? input.id : "",
    })),
  );
}
