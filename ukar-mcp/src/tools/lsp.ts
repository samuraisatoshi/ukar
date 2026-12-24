/**
 * LSP MCP tool definitions — forwards POST /tools/lsp.* to ukar-core.
 *
 * Tools (4):
 *   lsp.document-symbols  — List symbols defined in a source file
 *   lsp.find-references   — Find all references to a symbol in a file
 *   lsp.goto-definition   — Locate the definition of a symbol in a file
 *   lsp.workspace-symbols — Search for symbols across the workspace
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

/** Number of tools registered by registerLspTools. */
export const LSP_TOOL_COUNT = 4;

/** Registers all lsp.* tools on `server`. */
export function registerLspTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "lsp.document-symbols",
    {
      description:
        "List all top-level symbols (functions, types, classes, variables) defined in a source file. Supports Go, TypeScript, JavaScript, Python, and Java.",
      inputSchema: {
        file_path: z.string().min(1).describe("Absolute or relative path to the source file"),
      },
    },
    fwd("lsp.document-symbols"),
  );

  server.registerTool(
    "lsp.find-references",
    {
      description:
        "Find all references to a symbol in a file. Provide symbol name OR line+character position (LSP-spec). Returns {symbol, references:[{uri, range}], count}.",
      inputSchema: {
        file_path: z.string().min(1).describe("Absolute or relative path to the source file"),
        symbol: z.string().optional().describe("Symbol name to search for (or omit and use line+character)"),
        line: z.number().int().min(1).optional().describe("1-based line number of the cursor position"),
        character: z.number().int().min(0).optional().describe("0-based character offset within the line"),
      },
    },
    fwd("lsp.find-references"),
  );

  server.registerTool(
    "lsp.goto-definition",
    {
      description:
        "Locate the definition of a symbol. Provide symbol name OR line+character position (LSP-spec). Returns {symbol, found, location:{uri, range}}.",
      inputSchema: {
        file_path: z.string().min(1).describe("Absolute or relative path to the source file"),
        symbol: z.string().optional().describe("Symbol name to find the definition of (or omit and use line+character)"),
        line: z.number().int().min(1).optional().describe("1-based line number of the cursor position"),
        character: z.number().int().min(0).optional().describe("0-based character offset within the line"),
      },
    },
    fwd("lsp.goto-definition"),
  );

  server.registerTool(
    "lsp.workspace-symbols",
    {
      description:
        "Search for symbols matching a query across all source files in a workspace directory. Skips .git, node_modules, and vendor directories. Returns up to 200 results.",
      inputSchema: {
        query: z.string().describe("Symbol name fragment to search for (empty string returns all symbols)"),
        workspace_root: z.string().min(1).describe("Root directory of the workspace to search"),
      },
    },
    fwd("lsp.workspace-symbols"),
  );
}
