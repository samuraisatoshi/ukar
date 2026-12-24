// ref.read (model name ref_read): pages a stored reference by lines via POST /tools/ref.read.
// CD-UKAR-RECEIPT-REFERENCE-CONTRACT: the one tool that reads what a receipt or a cut points to.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerRefReadTools. */
export const REF_READ_TOOL_COUNT = 1;

export const REF_READ_DEFAULT_LIMIT = 120;
export const REF_READ_MAX_LIMIT = 400;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export function registerRefReadTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "ref.read",
    {
      description:
        "Read a stored reference (ref:<kind>:<id>) by line range. Use it for the rest of a receipt, a cut result or a big payload.",
      inputSchema: {
        ref: z.string().regex(/^ref:[A-Za-z0-9_-]+:\S+$/, "ref must look like ref:<kind>:<id>"),
        offset: z.number().int().min(0).optional().describe("First line, 0-based (default 0)"),
        limit: z.number().int().min(1).max(REF_READ_MAX_LIMIT).optional()
          .describe("Lines to return (default 120, max 400)"),
      },
    },
    async (input: { ref: string; offset?: number; limit?: number }): Promise<CallToolResult> =>
      toResult(
        await client.callTool("ref.read", {
          ref: input.ref,
          offset: input.offset ?? 0,
          limit: input.limit ?? REF_READ_DEFAULT_LIMIT,
        }),
      ),
  );
}
