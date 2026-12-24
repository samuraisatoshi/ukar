/**
 * File Manager Write MCP tool definitions — forwards POST /tools/file.* to ukar-core.
 *
 * Tools (6):
 *   file.edit-lines      — Replace a line range with anti-drift guard
 *   file.edit-symbol     — Resolve symbol via LSP then replace its declaration line
 *   file.append-section  — Append content under a Markdown heading
 *   file.add-heading     — Add a new heading at end of a Markdown file
 *   file.write-section   — Replace body of a Markdown heading section
 *   file.add-bullet      — Append a bullet item to a Markdown file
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

/** Number of tools registered by registerFileManagerWriteTools. */
export const FILEMANAGER_WRITE_TOOL_COUNT = 6;

/** Registers all file-manager write tools on `server`. */
export function registerFileManagerWriteTools(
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
    "file.edit-lines",
    {
      description:
        "Replace a line range in any source file. Returns a diff preview (±3 context lines) and lines delta. Use expected_first_line/expected_last_line as an anti-drift guard — if either doesn't match, returns an error rather than applying a corrupt patch.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("File path relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        start_line: z.number().int().min(1).describe("1-indexed start line (inclusive)"),
        end_line: z.number().int().min(1).describe("1-indexed end line (inclusive)"),
        new_content: z.string().describe("Replacement content (may be multi-line)"),
        expected_first_line: z
          .string()
          .optional()
          .describe(
            "Expected trimmed content of start_line for drift protection — edit is rejected if it doesn't match",
          ),
        expected_last_line: z
          .string()
          .optional()
          .describe(
            "Expected trimmed content of end_line for drift protection — edit is rejected if it doesn't match",
          ),
      }),
    },
    fwd("file.edit-lines"),
  );

  server.registerTool(
    "file.edit-symbol",
    {
      description:
        "Replace a named symbol's FULL BODY (not just its declaration line). It resolves the symbol via the domain map first (free, precise — requires the file to have been analyzed). When the domain map has no usable entry, it falls back to a live LSP lookup (single declaration-line only). Check the response's 'resolution' field ('domainmap' vs 'lsp-fallback-single-line') to know which happened. Use 'kind' and/or 'container' (the enclosing class/receiver name) to disambiguate when multiple symbols share the same name.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("File path relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        symbol: z.string().describe("Exact symbol name"),
        kind: z
          .string()
          .optional()
          .describe("Symbol kind filter (function, class, method, var) for disambiguation"),
        container: z
          .string()
          .optional()
          .describe("Enclosing class/receiver name for disambiguation, e.g. 'Foo' to resolve Bar in pkg.Foo.Bar rather than another Bar in the same file"),
        new_content: z.string().describe("Replacement content for the symbol's whole body when resolution=='domainmap'; for the declaration line only when resolution=='lsp-fallback-single-line'"),
      }),
    },
    fwd("file.edit-symbol"),
  );

  server.registerTool(
    "file.append-section",
    {
      description:
        "Append content under a Markdown heading. If the section does not exist, creates it at end of file. Only supports .md files.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Path to .md file relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        heading: z
          .string()
          .describe("Heading text (without # prefix, case-insensitive)"),
        content: z.string().describe("Content to append under the heading"),
      }),
    },
    fwd("file.append-section"),
  );

  server.registerTool(
    "file.add-heading",
    {
      description:
        "Add a new heading at the end of a Markdown file, with optional content. Only supports .md files.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Path to .md file relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        heading: z.string().describe("Heading text (without # prefix)"),
        level: z
          .number()
          .int()
          .min(1)
          .max(6)
          .optional()
          .describe("Heading level 1-6 (default: 2)"),
        content: z
          .string()
          .optional()
          .describe("Optional content to place under the new heading"),
      }),
    },
    fwd("file.add-heading"),
  );

  server.registerTool(
    "file.write-section",
    {
      description:
        "Replace the body of a Markdown heading section with new content. Creates the section at end of file if not found. Only supports .md files.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Path to .md file relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        heading: z
          .string()
          .describe("Heading text (without # prefix, case-insensitive)"),
        content: z.string().describe("New content to replace the section body"),
      }),
    },
    fwd("file.write-section"),
  );

  server.registerTool(
    "file.add-bullet",
    {
      description:
        "Append a bullet item to a Markdown file. If 'section' is provided, appends under that heading; otherwise appends at end of file. Only supports .md files.",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        path: z.string().describe("Path to .md file relative to the workspace, or absolute within the workspace group (orchestrator + components); outside the group is rejected"),
        bullet: z.string().describe("Bullet text (without leading '- ')"),
        section: z
          .string()
          .optional()
          .describe("Optional heading to append the bullet under"),
      }),
    },
    fwd("file.add-bullet"),
  );
}
