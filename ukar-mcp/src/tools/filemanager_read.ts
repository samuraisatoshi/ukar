/**
 * File Manager Read MCP tool definitions — forwards POST /tools/file.* to ukar-core.
 *
 * Tools (4):
 *   file.read         — Read file with paginated, line-numbered output
 *   file.read-section — Extract content under a Markdown heading
 *   file.search       — Regex search with surrounding context lines
 *   file.info         — File metadata (size, lines, extension) without reading content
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

/** Number of tools registered by registerFileManagerReadTools. */
export const FILEMANAGER_READ_TOOL_COUNT = 4;

/** Registers all file-manager read tools on `server`. */
export function registerFileManagerReadTools(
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
    "file.read",
    {
      description:
        "Read a file with paginated, line-numbered output. Returns content as 'N: line' format for easy navigation. Use offset and limit to page through large files. Blocked for sensitive types (.env, .pem, .key, credentials, .db).",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("File path relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        offset: z
          .number()
          .int()
          .min(1)
          .optional()
          .describe("1-indexed line to start from (default: 1)"),
        limit: z
          .number()
          .int()
          .min(1)
          .optional()
          .describe("Number of lines to return (default: 200)"),
      }),
    },
    fwd("file.read"),
  );

  server.registerTool(
    "file.read-section",
    {
      description:
        "Extract content under a Markdown heading (case-insensitive). Returns all lines under the heading until the next same-or-higher level heading. Only supports .md files.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Path to .md file relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        heading: z
          .string()
          .describe("Heading text to find (without # prefix, case-insensitive)"),
      }),
    },
    fwd("file.read-section"),
  );

  server.registerTool(
    "file.search",
    {
      description:
        "Search for a regex pattern in a file. Returns all matches with surrounding context lines. Falls back to literal string search if pattern is invalid regex.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("File path relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        pattern: z.string().describe("Regex pattern or literal string to search"),
        context_lines: z
          .number()
          .int()
          .min(0)
          .optional()
          .describe("Lines of context around each match (default: 3)"),
      }),
    },
    fwd("file.search"),
  );

  server.registerTool(
    "file.info",
    {
      description:
        "Return file metadata (exists, extension, size in bytes, line count, is directory) without reading content. Use this to decide whether and how to read a file.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("File path relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
      }),
    },
    fwd("file.info"),
  );
}
