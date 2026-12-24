// memory.audit and memory.index-rebuild (model names memory_audit and memory_index-rebuild):
// audit the memory index of the workspace and rebuild it, via POST /tools/memory.audit and /tools/memory.index-rebuild.
// CD-MEMORY-MCP-TOOL-D1: Oracle guide docs/oracle-guides/memory-tools.md. The tools take no path: the core finds the folder.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerMemoryTools. */
export const MEMORY_TOOL_COUNT = 2;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

const AUDIT_INPUTS = ["verify"] as const;
const REBUILD_INPUTS = ["confirm", "min_top3", "max_drop"] as const;

/**
 * Builds the body from the known inputs only, so that nothing else reaches the core, a path least of all.
 * An input that the caller left out stays out of the body, so the core uses its default.
 */
function bodyOf(input: Record<string, unknown>, keys: readonly string[]): Record<string, unknown> {
  return Object.fromEntries(keys.filter((k) => input[k] !== undefined).map((k) => [k, input[k]]));
}

/** Registers memory.audit and memory.index-rebuild on `server` (ukar-workspace profile). */
export function registerMemoryTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "memory.audit",
    {
      description:
        "Audit the memory index of this workspace. " +
        "The tool changes no file. " +
        "It finds the memory folder by itself, so give no path. " +
        "It returns numbers and file names, and never the text of a memory. " +
        "The answer shows the size of the index now and the size of the index that a rebuild would write. " +
        "It also shows the hook length of the new index, and the runway. " +
        "The runway is how many more memories fit before the hooks fall under 40 characters. " +
        "It lists the memory files that no line points to, and the lines that point to no file. " +
        "With verify true, it also measures how often an index line finds its memory again, for the index now and for the new index. " +
        "Verify needs the local embedding model.",
      inputSchema: {
        verify: z
          .boolean()
          .optional()
          .describe("Measure how often an index line finds its memory again. It needs the local embedding model. The default is false."),
      },
    },
    async (input: { verify?: boolean }): Promise<CallToolResult> => toResult(await client.callTool("memory.audit", bodyOf(input, AUDIT_INPUTS))),
  );

  server.registerTool(
    "memory.index-rebuild",
    {
      description:
        "Rebuild the memory index of this workspace from its memory files. " +
        "Without confirm, the call is a dry run. " +
        "A dry run changes no file. " +
        "It shows the size of the new index, the checks and their result. " +
        "The new index has plain lines: the file name and a hook. " +
        "Each hook is as long as the size limit allows. " +
        "A write needs confirm true. " +
        "Before a write, the tool keeps a backup of the old index and checks the backup. " +
        "The tool refuses to write when the new index is over its size limit. " +
        "If even the shortest hook does not fit, the reason tells you to archive or merge memories. " +
        "It also refuses when fewer memories than min_top3 are found again by their index line. " +
        "It refuses when the index changed after the plan. " +
        "It finds the memory folder by itself, so give no path. " +
        "It needs the local embedding model.",
      inputSchema: {
        confirm: z.boolean().optional().describe("Write the new index. Without it, the call is a dry run."),
        min_top3: z
          .number()
          .min(0)
          .max(1)
          .optional()
          .describe("The lowest share of memories that their index line must find again. The default is 0.9."),
        max_drop: z
          .number()
          .min(0)
          .max(1)
          .optional()
          .describe("The largest fall of that share, compared with the index now. The default is no limit."),
      },
    },
    async (input: { confirm?: boolean; min_top3?: number; max_drop?: number }): Promise<CallToolResult> =>
      toResult(await client.callTool("memory.index-rebuild", bodyOf(input, REBUILD_INPUTS))),
  );
}
