/**
 * domainmap.view-export MCP tool definition (CD-DOMAINMAP-VIEW-EXPORT).
 * Split out of domainmap.ts to keep the 550-LOC guardrail headroom, same
 * precedent as domainmap_roots.ts.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Lifts a CoreResult into the MCP CallToolResult shape. */
function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers the domainmap.view-export tool on `server`. */
export function registerDomainMapViewExportTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "domainmap.view-export",
    {
      description:
        "Generates a self-contained interactive HTML graph of the workspace's " +
        "domain map. The graph is force-directed. The nodes are package-level and " +
        "clustered by truncated path. The graph aggregates data from " +
        "EntityRepo/RelationRepo. It shows the top max_nodes nodes by entity count. " +
        "The tool enriches each node's side panel with kanban docs that mention its " +
        "package path (epics/cards/cardtasks). The match is a heuristic substring " +
        "match — not a structured index, false positives/negatives expected. When " +
        "the workspace has a git repository, the side panel also shows the commit " +
        "history of the node. Writes the HTML to disk. The root (or the workspace's " +
        "own directory) must already exist and resolve inside the server's analyze " +
        "base. An out-of-base or nonexistent root is rejected with 400, " +
        "CD-DOMAINMAP-ROOTS-HARDENING discipline. The tool returns the written path " +
        "plus counts.",
      inputSchema: {
        workspace_id: z.string(),
        root: z.string().optional().describe(
          "Directory to write domainmap-graph.html into. Omit to use the " +
          "workspace's own registered directory. Must already exist and " +
          "resolve inside the analyze base or the workspace directory.",
        ),
        max_nodes: z.number().int().positive().optional().describe("Default 80."),
        cluster_depth: z.number().int().positive().optional().describe("Default 2."),
        max_docs_per_node: z.number().int().positive().optional().describe("Default 10."),
        max_commits_per_node: z.number().int().positive().optional().describe("Default 30."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.view-export", input)),
  );
}
