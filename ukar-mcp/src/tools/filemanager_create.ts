/**
 * File Manager Create MCP tool definition — forwards POST /tools/file.create to ukar-core.
 *
 * Tools (1):
 *   file.create — Create a new file; sections is a map[string]any forwarded as-is to the Go backend.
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



// ── Tool count export ─────────────────────────────────────────────────────────

/** Number of tools registered by registerFileManagerCreateTools. */
export const FILEMANAGER_CREATE_TOOL_COUNT = 1;

/** Registers the file.create tool on `server`. */
export function registerFileManagerCreateTools(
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
    "file.create",
    {
      description:
        "Create a new file using a map of named sections forwarded to ukar-core. The 'type' field drives rendering. Data types (json/yaml/toml) write key/value pairs. Type 'md' uses the 'title' and 'body' keys. Code types (go/ts/js/py/kt/rs) and 'raw' use 'body' for verbatim content. Type is inferred from the file extension when omitted. Returns an error if the file already exists and overwrite is false.",

      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Absolute path for the new file"),
        type: z
          .enum(["json", "yaml", "toml", "md", "go", "ts", "js", "py", "kt", "rs", "xml", "plist", "raw"])
          .optional()
          .describe("File type — inferred from extension if omitted"),
        overwrite: z
          .boolean()
          .default(false)
          .describe("Replace existing file; false → error if the file already exists"),
        sections: z
          .record(z.string(), z.unknown())
          .describe("Map of named content sections (key → value). Structure depends on file type. Data types (json/yaml/toml) use arbitrary key/value pairs. Type 'md' uses 'title' and 'body' strings. Code types (go/ts/js/py/kt/rs) use 'body' for raw source. Type 'raw' uses 'body' for verbatim content."),


      }),
    },
    fwd("file.create"),
  );
}
