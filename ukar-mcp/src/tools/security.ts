/**
 * RBAC/Security MCP tool definitions — forwards POST /tools/rbac.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/rbac.go.
 * Zero business logic: each handler is a thin callTool forward.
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

/** Number of tools registered by registerSecurityTools. */
export const SECURITY_TOOL_COUNT = 7;

/** Registers all rbac.* tools on `server`. */
export function registerSecurityTools(server: McpServer, client: CoreClient): void {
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
    "rbac.policy-show",
    "Show the current RBAC policy. Returns the policy content, cache SHA, and last-fetched timestamp. Returns {status: 'disabled'} when RBAC is not configured.",
    {},
  );

  tool(
    "rbac.policy-audit",
    "Audit the calling user's effective RBAC role and denied tools. Resolves identity via az-cli + MS Graph, then evaluates against the current policy. Returns {status: 'disabled'} when RBAC is not configured.",
    {},
  );

  tool(
    "rbac.policy-validate",
    "Validate the current RBAC policy for schema correctness and cross-reference integrity (role toolGroup refs must exist). Returns {valid, errors[]}.",
    {},
  );

  tool(
    "rbac.policy-update",
    "Update the RBAC policy by creating an Azure DevOps pull request with the new YAML content. Requires plugin-admin role in production.",
    {
      newContent: z.string().min(1).describe("Full YAML content of the new rbac-policy.yaml"),
      description: z.string().min(1).describe("Pull request description explaining the change"),
    },
  );

  tool(
    "security.api-key-create",
    "Create a persistent hashed MCP API key with optional workspace and profile scopes.",
    {
      name: z.string().min(1).describe("Human-readable API key label"),
      allowed_workspaces: z.array(z.string()).optional().describe("Optional workspace allowlist"),
      allowed_profiles: z.array(z.string()).optional().describe("Optional MCP profile allowlist"),
      ttl_days: z.number().int().min(0).optional().describe("Optional lifetime in days; 0 means no expiry"),
    },
  );

  tool(
    "security.api-key-list",
    "List persistent MCP API key metadata without hashes or secrets.",
    {},
  );

  tool(
    "security.api-key-revoke",
    "Revoke a persistent MCP API key by identifier.",
    {
      id: z.string().min(1).describe("API key identifier to revoke"),
    },
  );
}
