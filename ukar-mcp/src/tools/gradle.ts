/**
 * Gradle MCP tool definitions — forwards POST /tools/gradle.* to ukar-core.
 *
 * Tools (5):
 *   gradle.get       — Read a value from a build.gradle file
 *   gradle.set       — Write a value into a build.gradle file
 *   gradle.search    — Search for a pattern in a build.gradle file
 *   gradle.list-deps — List all dependency declarations
 *   gradle.schema    — Return the structural schema of a build.gradle file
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

/** Number of tools registered by registerGradleTools. */
export const GRADLE_TOOL_COUNT = 5;

/** Registers all gradle.* tools on `server`. */
export function registerGradleTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "gradle.get",
    {
      description: "Read a named property value from a build.gradle file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the build.gradle file"),
        key: z.string().min(1).describe("Property key to read (e.g. 'version', 'group')"),
      },
    },
    fwd("gradle.get"),
  );

  server.registerTool(
    "gradle.set",
    {
      description: "Write or update a named property value in a build.gradle file.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the build.gradle file"),
        key: z.string().min(1).describe("Property key to set"),
        value: z.string().describe("New value for the property"),
      },
    },
    fwd("gradle.set"),
  );

  server.registerTool(
    "gradle.search",
    {
      description: "Search for a text pattern in a build.gradle file. Returns matching lines with line numbers.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the build.gradle file"),
        pattern: z.string().describe("Text pattern to search for (case-insensitive)"),
      },
    },
    fwd("gradle.search"),
  );

  server.registerTool(
    "gradle.list-deps",
    {
      description: "List all dependency declarations in a build.gradle file, parsed into group:name:version components.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the build.gradle file"),
      },
    },
    fwd("gradle.list-deps"),
  );

  server.registerTool(
    "gradle.schema",
    {
      description: "Return the structural schema of a build.gradle file: top-level sections (plugins, dependencies, etc.) and property keys.",
      inputSchema: {
        file_path: z.string().min(1).describe("Path to the build.gradle file"),
      },
    },
    fwd("gradle.schema"),
  );
}
