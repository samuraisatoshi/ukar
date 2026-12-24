/**
 * FileFormat XP MCP tool definitions — forwards POST /tools/xml.*, plist.* to ukar-core.
 *
 * Tools (12):
 *   XML (6):   xml.get, xml.set, xml.delete-key, xml.list-keys, xml.schema, xml.search
 *   Plist (6): plist.get, plist.set, plist.delete-key, plist.list-keys, plist.schema, plist.search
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

/** Number of tools registered by registerFileFormatXPTools. */
export const FILEFORMAT_XP_TOOL_COUNT = 12;

/** Registers all xml.* and plist.* tools on `server`. */
export function registerFileFormatXPTools(
  server: McpServer,
  client: CoreClient
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  // ── XML ───────────────────────────────────────────────────────────────────

  server.registerTool(
    "xml.get",
    {
      description: "Retrieve the text content of a top-level XML element.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
        key: z.string().min(1).describe("Element name to retrieve"),
      },
    },
    fwd("xml.get"),
  );

  server.registerTool(
    "xml.set",
    {
      description: "Set or insert a top-level XML element's text content.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
        key: z.string().min(1).describe("Element name to set"),
        value: z.string().describe("New text content for the element"),
      },
    },
    fwd("xml.set"),
  );

  server.registerTool(
    "xml.delete-key",
    {
      description: "Remove a top-level XML element by name.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
        key: z.string().min(1).describe("Element name to delete"),
      },
    },
    fwd("xml.delete-key"),
  );

  server.registerTool(
    "xml.list-keys",
    {
      description: "List all direct-child element names of the root XML element.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
      },
    },
    fwd("xml.list-keys"),
  );

  server.registerTool(
    "xml.schema",
    {
      description: "Return the inferred schema (element names and content types) of an XML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
      },
    },
    fwd("xml.schema"),
  );

  server.registerTool(
    "xml.search",
    {
      description: "Search for a pattern in element names or text content of an XML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the XML file"),
        pattern: z.string().describe("Substring to search for"),
      },
    },
    fwd("xml.search"),
  );

  // ── Plist ─────────────────────────────────────────────────────────────────

  server.registerTool(
    "plist.get",
    {
      description: "Retrieve the value of a top-level key from a plist file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
        key: z.string().min(1).describe("Key to retrieve"),
      },
    },
    fwd("plist.get"),
  );

  server.registerTool(
    "plist.set",
    {
      description: "Set a string value for a top-level key in a plist file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
        key: z.string().min(1).describe("Key to write"),
        value: z.string().describe("New value"),
      },
    },
    fwd("plist.set"),
  );

  server.registerTool(
    "plist.delete-key",
    {
      description: "Remove a top-level key from a plist file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
        key: z.string().min(1).describe("Key to delete"),
      },
    },
    fwd("plist.delete-key"),
  );

  server.registerTool(
    "plist.list-keys",
    {
      description: "List all top-level keys in a plist file with their types.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
      },
    },
    fwd("plist.list-keys"),
  );

  server.registerTool(
    "plist.schema",
    {
      description: "Return the inferred schema (key names and types) of a plist file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
      },
    },
    fwd("plist.schema"),
  );

  server.registerTool(
    "plist.search",
    {
      description: "Search for a pattern in the keys or values of a plist file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the plist file"),
        pattern: z.string().describe("Substring to search for"),
      },
    },
    fwd("plist.search"),
  );
}
