/**
 * Data CSV MCP tool — queries CSV files with filter/project/limit.
 *
 * Tools (1):
 *   data.csv-query — read CSV, filter rows, project columns, return JSON array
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

/** Number of tools registered by registerDataCsvTools. */
export const DATA_CSV_TOOL_COUNT = 1;

/** Registers all data.csv-* tools on `server`. */
export function registerDataCsvTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "data.csv-query",
    {
      description:
        "Query a CSV file: filter rows, project columns, limit output. Returns {rows: [{col: val}], count}. " +
        "Provide workspace_id to resolve file_path relative to workspace.Directory (preferred). " +
        "Without workspace_id the server falls back to UKAR_WORKSPACE_ROOT.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Workspace ID — resolves file_path against workspace.Directory"),
        file_path: z.string().min(1).describe("Absolute or workspace-relative path to the CSV file"),
        filter: z
          .object({
            column: z.string().describe("Column name to filter on"),
            op: z.enum(["eq", "ne", "gt", "lt", "contains"]).describe("Filter operator"),
            value: z.string().describe("Value to compare against"),
          })
          .optional()
          .describe("Optional row filter predicate"),
        columns: z.array(z.string()).optional().describe("Columns to include in output (all if omitted)"),
        limit: z.number().int().min(1).max(1000).optional().describe("Max rows to return (default 100)"),
      },
    },
    fwd("data.csv-query"),
  );
}
