/**
 * FileFormat JYT MCP tool definitions — forwards POST /tools/json.*, yaml.*, toml.* to ukar-core.
 *
 * Tools (15):
 *   JSON (4):  json.array-push, json.delete-key, json.list-keys, json.schema
 *   YAML (5):  yaml.add-comment, yaml.delete-key, yaml.list-keys, yaml.schema, yaml.search
 *   TOML (6):  toml.get, toml.set, toml.delete-key, toml.list-keys, toml.schema, toml.search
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

/** Number of tools registered by registerFileFormatJYTTools. */
export const FILEFORMAT_JYT_TOOL_COUNT = 15;

/** Registers all json.*, yaml.*, toml.* tools on `server`. */
export function registerFileFormatJYTTools(
  server: McpServer,
  client: CoreClient
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  // ── JSON ──────────────────────────────────────────────────────────────────

  server.registerTool(
    "json.array-push",
    {
      description: "Append a value to an array at key inside a JSON file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the JSON file"),
        key: z.string().min(1).describe("Top-level key whose value is the target array"),
        value: z.string().describe("JSON-encoded value to append"),
      },
    },
    fwd("json.array-push"),
  );

  server.registerTool(
    "json.delete-key",
    {
      description: "Remove a top-level key from a JSON file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the JSON file"),
        key: z.string().min(1).describe("Key to delete"),
      },
    },
    fwd("json.delete-key"),
  );

  server.registerTool(
    "json.list-keys",
    {
      description: "List all top-level keys in a JSON file with their types.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the JSON file"),
      },
    },
    fwd("json.list-keys"),
  );

  server.registerTool(
    "json.schema",
    {
      description: "Return the inferred schema (key names and types) of a JSON file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the JSON file"),
      },
    },
    fwd("json.schema"),
  );

  // ── YAML ──────────────────────────────────────────────────────────────────

  server.registerTool(
    "yaml.add-comment",
    {
      description: "Add an inline comment to a key in a YAML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the YAML file"),
        key: z.string().min(1).describe("Top-level key to annotate"),
        comment: z.string().describe("Comment text (without leading #)"),
      },
    },
    fwd("yaml.add-comment"),
  );

  server.registerTool(
    "yaml.delete-key",
    {
      description: "Remove a top-level key from a YAML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the YAML file"),
        key: z.string().min(1).describe("Key to delete"),
      },
    },
    fwd("yaml.delete-key"),
  );

  server.registerTool(
    "yaml.list-keys",
    {
      description: "List all top-level keys in a YAML file with their types.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the YAML file"),
      },
    },
    fwd("yaml.list-keys"),
  );

  server.registerTool(
    "yaml.schema",
    {
      description: "Return the inferred schema (key names and types) of a YAML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the YAML file"),
      },
    },
    fwd("yaml.schema"),
  );

  server.registerTool(
    "yaml.search",
    {
      description: "Search for a pattern in the keys or values of a YAML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the YAML file"),
        pattern: z.string().describe("Substring to search for"),
      },
    },
    fwd("yaml.search"),
  );

  // ── TOML ──────────────────────────────────────────────────────────────────

  server.registerTool(
    "toml.get",
    {
      description: "Retrieve the value of a top-level key from a TOML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
        key: z.string().min(1).describe("Top-level key to read"),
      },
    },
    fwd("toml.get"),
  );

  server.registerTool(
    "toml.set",
    {
      description: "Set a string value for a key in a TOML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
        key: z.string().min(1).describe("Top-level key to write"),
        value: z.string().describe("New value (stored as a quoted string)"),
      },
    },
    fwd("toml.set"),
  );

  server.registerTool(
    "toml.delete-key",
    {
      description: "Remove a top-level key from a TOML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
        key: z.string().min(1).describe("Key to delete"),
      },
    },
    fwd("toml.delete-key"),
  );

  server.registerTool(
    "toml.list-keys",
    {
      description: "List all top-level keys in a TOML file with their types.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
      },
    },
    fwd("toml.list-keys"),
  );

  server.registerTool(
    "toml.schema",
    {
      description: "Return the inferred schema (key names and types) of a TOML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
      },
    },
    fwd("toml.schema"),
  );

  server.registerTool(
    "toml.search",
    {
      description: "Search for a pattern in the keys or values of a TOML file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the TOML file"),
        pattern: z.string().describe("Substring to search for"),
      },
    },
    fwd("toml.search"),
  );
}
