/**
 * IBOM MCP tool definitions — forwards POST /tools/ibom.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/ibom.go. Zero
 * business logic: each handler is a thin callTool forward.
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

/** Number of tools registered by registerIbomTools. */
export const IBOM_TOOL_COUNT = 4;

/** Registers all ibom.* tools on `server`. */
export function registerIbomTools(server: McpServer, client: CoreClient): void {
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
    "ibom.bill-of-materials",
    "Generate a full Infrastructure Bill of Materials (IBOM) report. Scans code dependencies vs manifest declarations and reports PASS/WARN/FAIL.",
    {
      workspaceId: z.string().optional().describe("Workspace identifier (uses default workspace if omitted)"),
      manifestPath: z.string().optional().describe("Override path to deploy.ukar.yaml"),
    },
  );

  tool(
    "ibom.infra-verify",
    "Verify that cloud resources declared in deploy.ukar.yaml actually exist in the provider (GCP). Checks secrets, parameters, buckets, queues, and pubsub topics.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
      environment: z.string().optional().describe("Target environment (dev/staging/prod)"),
    },
  );

  tool(
    "ibom.service-deps",
    "Analyze cross-service dependencies. Detects service URL env vars (*_URL, *_HOST, *_ENDPOINT) and maps them to declared services. Flags unresolvable dependencies.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
    },
  );

  tool(
    "ibom.port-validate",
    "Validate Dockerfile EXPOSE port against the port declared in deploy.ukar.yaml. Reports MATCH or MISMATCH.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
    },
  );
}
