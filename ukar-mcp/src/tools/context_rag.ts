/**
 * Context RAG MCP tool definitions — forwards to ukar-core context.rag-* endpoints.
 *
 * Tools (2):
 *   context.rag-search   — semantic search over context memory (notes, sessions, checkpoints)
 *   context.rag-reindex  — trigger reindex of context-namespace documents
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

/** Number of tools registered by registerContextRagTools. */
export const CONTEXT_RAG_TOOL_COUNT = 2;

/** Registers context.rag-search and context.rag-reindex tools on `server`. */
export function registerContextRagTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "context.rag-search",
    {
      description:
        "Semantic search over context memory (notes, sessions, checkpoints) using Ollama embeddings. Returns results ranked by similarity.",
      inputSchema: z.object({
        query: z.string().describe("Natural language search query."),
        limit: z.number().int().min(1).max(50).optional().describe("Max results (default 10)."),
        min_similarity: z.number().min(0).max(1).optional().describe("Min similarity threshold (default 0.6)."),
        source_types: z
          .array(z.enum(["note", "session", "checkpoint"]))
          .optional()
          .describe("Filter by source type."),
        tags: z.array(z.string()).optional().describe("Filter by tags (any match)."),
        from_date: z.string().optional().describe("ISO date lower bound."),
        to_date: z.string().optional().describe("ISO date upper bound."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.rag-search", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "context.rag-reindex",
    {
      description:
        "Trigger reindex of all context-namespace documents (notes, sessions, checkpoints) in the vector store.",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("context.rag-reindex", (input ?? {}) as Record<string, unknown>)),
  );
}
