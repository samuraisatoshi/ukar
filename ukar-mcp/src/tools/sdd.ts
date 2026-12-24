/**
 * SDD MCP tool definitions — forwards POST /tools/sdd.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/sdd.go.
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

/** Number of tools registered by registerSddTools. */
export const SDD_TOOL_COUNT = 3;

/** Registers all sdd.* tools on `server`. */
export function registerSddTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const sddInputSchema = {
    title: z.string().min(1).describe("Human-readable name of the domain or feature"),
    components: z
      .string()
      .optional()
      .describe("Component descriptions, one per line (e.g. 'CreateOrder\\nCancelOrder')"),
    interfaces: z
      .string()
      .optional()
      .describe("Interface or port definitions, one per line (e.g. 'OrderRepository\\nPaymentGateway')"),
    dataModels: z
      .string()
      .optional()
      .describe("Data model descriptions, one per line (e.g. 'Order\\nOrderItem')"),
  };

  server.registerTool(
    "sdd.code-scaffold",
    {
      description:
        "Generate a Go domain skeleton (entity, ports, use-cases files) from an SDD document. " +
        "Returns annotated Go source sections separated by file markers.",
      inputSchema: sddInputSchema,
    },
    fwd("sdd.code-scaffold"),
  );

  server.registerTool(
    "sdd.spec-scaffold",
    {
      description:
        "Generate a TLA+ specification skeleton from an SDD document. " +
        "Produces Init, Next, invariants and one action per component.",
      inputSchema: sddInputSchema,
    },
    fwd("sdd.spec-scaffold"),
  );

  server.registerTool(
    "sdd.test-scaffold",
    {
      description:
        "Generate a Go test skeleton from an SDD document. " +
        "Each component maps to an AC-traced test function with t.Skip stubs.",
      inputSchema: sddInputSchema,
    },
    fwd("sdd.test-scaffold"),
  );
}
