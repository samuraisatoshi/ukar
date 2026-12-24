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

export const FILEMANAGER_DELETE_TOOL_COUNT = 1;

export function registerFileManagerDeleteTools(
  server: McpServer,
  client: CoreClient,
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(
        await client.callTool(tool, (input ?? {}) as Record<string, unknown>),
      );

  server.registerTool(
    "file.delete",
    {
      description:
        "Delete a file or directory at the given path. Idempotent — returns deleted:false when the path does not exist. Use recursive:true to remove non-empty directories. Blocked paths (sensitive files or outside FILE_BASE_PATH) are rejected with an error.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Relative path (from FILE_BASE_PATH) of the file or directory to delete"),
        recursive: z
          .boolean()
          .default(false)
          .describe("Remove non-empty directories recursively; false → error if directory is not empty"),
      }),
    },
    fwd("file.delete"),
  );
}
