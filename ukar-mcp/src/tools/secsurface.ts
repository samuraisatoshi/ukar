// security.surface-check (model name security_surface-check): POST /tools/security.surface-check.
// CD-SECSURF-EVALUATOR: the deterministic security surface check of a workspace commit.
// Guide: docs/oracle-guides/security-surface-check.md.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerSecSurfaceTools. */
export const SECSURFACE_TOOL_COUNT = 1;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export function registerSecSurfaceTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "security.surface-check",
    {
      description:
        "Run the deterministic security surface check of a workspace commit. Returns the verdict summary, " +
        "the failing and needs_evidence checks, the findings and a ref to the full report (read it with ref_read).",
      inputSchema: {
        workspace_id: z.string().min(1),
        sha: z.string().min(1).describe("Commit SHA or revision in the workspace repository; it is resolved to the full commit id"),
      },
    },
    async (input: { workspace_id: string; sha: string }): Promise<CallToolResult> =>
      toResult(await client.callTool("security.surface-check", input)),
  );
}
