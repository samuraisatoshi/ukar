/**
 * RAG Lifecycle MCP tool definitions — forwards to ukar-core rag.delete/update/status.
 *
 * Tools (3):
 *   rag.delete — remove a document from the RAG index
 *   rag.update — re-index a document (delete + re-add, idempotent by doc ID)
 *   rag.status — show RAG store status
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

/** Number of tools registered by registerRagLifecycleTools. */
export const RAG_LIFECYCLE_TOOL_COUNT = 3;

/** Registers rag.delete, rag.update, rag.status tools on `server`. */
export function registerRagLifecycleTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "rag.delete",
    {
      description: "Remove a document from the RAG index by document ID.",
      inputSchema: z.object({
        doc_id: z.string().describe("Document ID to remove from the index."),
        namespace: z.string().optional().describe("Optional namespace filter (context, oracle, or general)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.delete", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.update",
    {
      description:
        "Re-index a document (idempotent by doc ID — replaces existing chunks). Use to refresh stale embeddings.",
      inputSchema: z.object({
        document: z.object({
          id: z.string().describe("Unique document ID."),
          source: z.string().optional().describe("Source locator (file path, URL)."),
          text: z.string().describe("Updated document text content."),
          metadata: z.record(z.string(), z.string()).optional().describe("Metadata key-value pairs."),
        }),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.update", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.status",
    {
      description: "Show RAG vector store status (store type, health).",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.status", (input ?? {}) as Record<string, unknown>)),
  );
}
