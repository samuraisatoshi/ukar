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

export const FILEMANAGER_MOVE_TOOL_COUNT = 1;

export function registerFileManagerMoveTools(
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
    "file.move",
    {
      description:
        "Move or rename a file within the workspace. Returns an error if the destination already exists and overwrite is false.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        from: z.string().describe("Source path relative to the workspace base"),
        to: z.string().describe("Destination path relative to the workspace base"),
        overwrite: z
          .boolean()
          .default(false)
          .describe("Replace destination if it already exists; false → error if destination exists"),
      }),
    },
    fwd("file.move"),
  );
}
