/**
 * Vault MCP tool definitions — forwards POST /tools/vault.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/vault.go.
 * Zero business logic: each handler is a thin callTool forward.
 *
 * Tools (10):
 *   vault.read-section      — Read a section by heading path
 *   vault.write-section     — Write or append to a section
 *   vault.read-frontmatter  — Read YAML frontmatter
 *   vault.write-frontmatter — Merge updates into frontmatter
 *   vault.create-document   — Create a new markdown document
 *   vault.list-documents    — List documents in a folder
 *   vault.search            — Search documents for text patterns
 *   vault.read-table        — Read a markdown table
 *   vault.add-table-row     — Append a row to a table
 *   vault.update-table-row  — Update a row by matching a column value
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

/** Number of tools registered by registerVaultTools. */
export const VAULT_TOOL_COUNT = 10;

/** Registers all vault.* tools on `server`. */
export function registerVaultTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(
      name,
      {
        description,
        inputSchema: {
          ...inputSchema,
          workspace_id: z
            .string()
            .optional()
            .describe("Target workspace ID (optional; overrides session workspace)"),
        },
      },
      fwd(name),
    );
  };

  tool(
    "vault.read-section",
    "Read a specific section from a vault document by heading path. Returns the section content with all subsections.",
    {
      path: z.string().describe("Document path relative to vault root (e.g. 'projects/my-doc.md')"),
      headingPath: z.string().describe("Section heading path (e.g. 'Overview > Details')"),
    },
  );

  tool(
    "vault.write-section",
    "Write or update a section in a vault document. Can replace existing content or append to it.",
    {
      path: z.string().describe("Document path relative to vault root"),
      heading: z.string().describe("Section heading (without # prefix)"),
      content: z.string().describe("New section content"),
      mode: z.enum(["replace", "append"]).optional().describe("Write mode: replace (default) or append"),
    },
  );

  tool(
    "vault.read-frontmatter",
    "Read YAML frontmatter from a vault document. Returns all frontmatter key-value pairs.",
    {
      path: z.string().describe("Document path relative to vault root"),
    },
  );

  tool(
    "vault.write-frontmatter",
    "Merge updates into the YAML frontmatter of a vault document. Existing keys not in updates are preserved.",
    {
      path: z.string().describe("Document path relative to vault root"),
      updates: z.record(z.string(), z.unknown()).describe("Frontmatter fields to set or update"),
    },
  );

  tool(
    "vault.create-document",
    "Create a new markdown document in the vault. Optionally uses a template with variable substitution.",
    {
      path: z.string().describe("New document path relative to vault root (e.g. 'notes/new-doc.md')"),
      frontmatter: z.record(z.string(), z.unknown()).optional().describe("Frontmatter key-value pairs for the new document"),
      body: z.string().optional().describe("Document body content (markdown)"),
      template: z.string().optional().describe("Template document path to use (relative to vault root)"),
      templateVars: z.record(z.string(), z.string()).optional().describe("Template variable substitutions (key → value)"),
    },
  );

  tool(
    "vault.list-documents",
    "List all markdown documents in a vault folder. Returns summaries with title, tags, and created date.",
    {
      folder: z.string().optional().describe("Folder path relative to vault root (default: root)"),
    },
  );

  tool(
    "vault.search",
    "Search vault documents for text patterns. Returns matching lines with file paths and line numbers.",
    {
      query: z.string().describe("Search query (plain text or regex pattern)"),
      folder: z.string().optional().describe("Folder to search in (default: all documents)"),
    },
  );

  tool(
    "vault.read-table",
    "Read a markdown table from a vault document. Can specify a section heading and table index.",
    {
      path: z.string().describe("Document path relative to vault root"),
      heading: z.string().optional().describe("Section heading containing the table"),
      tableIndex: z.number().int().optional().describe("Table index within the section (default: 0)"),
    },
  );

  tool(
    "vault.add-table-row",
    "Append a new row to a markdown table in a vault document.",
    {
      path: z.string().describe("Document path relative to vault root"),
      values: z.array(z.string()).describe("Cell values for the new row (one per column)"),
      heading: z.string().optional().describe("Section heading containing the table"),
      tableIndex: z.number().int().optional().describe("Table index within the section (default: 0)"),
    },
  );

  tool(
    "vault.update-table-row",
    "Update a specific row in a markdown table by matching a column value.",
    {
      path: z.string().describe("Document path relative to vault root"),
      matchColumn: z.string().describe("Column name to match against (e.g. 'ID', 'Name')"),
      matchValue: z.string().describe("Value to match in the column"),
      updates: z.record(z.string(), z.string()).describe("Column updates to apply (column name → new value)"),
      heading: z.string().optional().describe("Section heading containing the table"),
      tableIndex: z.number().int().optional().describe("Table index within the section (default: 0)"),
    },
  );
}
