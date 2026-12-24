/**
 * Data YAML/JSON MCP tool definitions — dotPath get/set over YAML and JSON files.
 *
 * Tools (4):
 *   data-yaml-get  — read a value at dotPath (e.g. "servers.0.host") from YAML
 *   data-yaml-set  — write a value at dotPath in YAML (atomic, anchor-bomb safe)
 *   data-json-get  — read a value at dotPath from JSON
 *   data-json-set  — write a value at dotPath in JSON (atomic)
 *
 * SEC: sensitive key names (password, token, secret, …) are masked to "****"
 *      in all responses. file_path must be relative; path traversal is rejected.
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

/** Number of tools registered by registerDataYAMLJSONTools. */
export const DATA_YAML_JSON_TOOL_COUNT = 4;

/** Registers all data-yaml/json-* tools on `server`. */
export function registerDataYAMLJSONTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "data-yaml-get",
    {
      description:
        "Read the value at a dotPath key (e.g. 'servers.0.host') from a YAML file. " +
        "Provide workspace_id to resolve file_path against workspace.Directory. " +
        "Sensitive key names (password, token, secret, …) are masked to '****' in the response. " +
        "Returns {file_path, key, value, masked?}. value is null when the key is absent.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Workspace ID — resolves file_path against workspace.Directory"),
        file_path: z
          .string()
          .min(1)
          .describe("Relative path to the YAML file within the workspace root"),
        key: z
          .string()
          .min(1)
          .describe("Dot-separated path (e.g. 'database.host' or 'items.0.name')"),
      },
    },
    fwd("data-yaml-get"),
  );

  server.registerTool(
    "data-yaml-set",
    {
      description:
        "Write a string value at a dotPath key in a YAML file. Intermediate maps are created " +
        "if absent. Array elements can be addressed by numeric index (e.g. 'items.0.enabled'). " +
        "Writes atomically (temp-file + rename) to prevent corruption. " +
        "Rejects YAML anchor bombs (>10 aliases). " +
        "Provide workspace_id to resolve file_path against workspace.Directory. " +
        "Sensitive key names are masked to '****' in the response. " +
        "Returns {file_path, key, value, masked?}.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Workspace ID — resolves file_path against workspace.Directory"),
        file_path: z
          .string()
          .min(1)
          .describe("Relative path to the YAML file within the workspace root"),
        key: z
          .string()
          .min(1)
          .describe("Dot-separated path (e.g. 'database.password')"),
        value: z.string().describe("String value to set at the key"),
      },
    },
    fwd("data-yaml-set"),
  );

  server.registerTool(
    "data-json-get",
    {
      description:
        "Read the value at a dotPath key (e.g. 'config.timeout') from a JSON file. " +
        "Provide workspace_id to resolve file_path against workspace.Directory. " +
        "Sensitive key names (password, token, secret, …) are masked to '****' in the response. " +
        "Returns {file_path, key, value, masked?}. value is null when the key is absent.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Workspace ID — resolves file_path against workspace.Directory"),
        file_path: z
          .string()
          .min(1)
          .describe("Relative path to the JSON file within the workspace root"),
        key: z
          .string()
          .min(1)
          .describe("Dot-separated path (e.g. 'dependencies.lodash' or 'scripts.0')"),
      },
    },
    fwd("data-json-get"),
  );

  server.registerTool(
    "data-json-set",
    {
      description:
        "Write a string value at a dotPath key in a JSON file. Intermediate objects are created " +
        "if absent. Array elements can be addressed by numeric index. " +
        "Writes atomically (temp-file + rename) to prevent corruption. " +
        "Provide workspace_id to resolve file_path against workspace.Directory. " +
        "Sensitive key names are masked to '****' in the response. " +
        "Returns {file_path, key, value, masked?}.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Workspace ID — resolves file_path against workspace.Directory"),
        file_path: z
          .string()
          .min(1)
          .describe("Relative path to the JSON file within the workspace root"),
        key: z
          .string()
          .min(1)
          .describe("Dot-separated path (e.g. 'config.api_key')"),
        value: z.string().describe("String value to set at the key"),
      },
    },
    fwd("data-json-set"),
  );
}
