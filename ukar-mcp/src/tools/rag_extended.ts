/**
 * Extended RAG MCP tool definitions — rag.snippet, rag.metadata-search, rag.infra-topology-index.
 *
 * Tools (3):
 *   rag.snippet              — extract code lines with surrounding context
 *   rag.metadata-search      — semantic search filtered by metadata key/value pairs
 *   rag.infra-topology-index — index infra files (.tf/.yaml/.json) into topology namespace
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

/** Number of tools registered by registerRagExtendedTools. */
export const RAG_EXTENDED_TOOL_COUNT = 3;

/** Registers rag.snippet, rag.metadata-search, rag.infra-topology-index on `server`. */
export function registerRagExtendedTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "rag.snippet",
    {
      description:
        "Extract lines from a source file with optional surrounding context. " +
        "Returns line numbers and text for the requested range ± context_lines.",
      inputSchema: z.object({
        path: z.string().describe("Absolute file path."),
        start_line: z.number().int().min(1).describe("First line to include (1-based)."),
        end_line: z.number().int().min(1).describe("Last line to include (1-based, ≥ start_line)."),
        context_lines: z.number().int().min(0).optional().describe("Extra lines of context on each side (default 0)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.snippet", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.metadata-search",
    {
      description:
        "Semantic search over the RAG index with post-filtering by metadata key/value pairs. " +
        "Useful for scoping results to a specific env_var, cloud_provider, service, or namespace.",
      inputSchema: z.object({
        query: z.string().describe("Search query text."),
        k: z.number().int().min(1).optional().describe("Max results before filtering (default 10)."),
        filters: z.record(z.string(), z.string()).optional().describe("Metadata key→value pairs to filter by (all must match)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.metadata-search", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.infra-topology-index",
    {
      description:
        "Index infra files (.tf, .yaml, .yml, .json) under a workspace into the infra-topology namespace. " +
        "Files are delta-indexed (unchanged files skipped). Returns {indexed, skipped, errors}.",
      inputSchema: z.object({
        workspace_root: z.string().describe("Absolute workspace root path to walk for infra files."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.infra-topology-index", (input ?? {}) as Record<string, unknown>)),
  );
}
