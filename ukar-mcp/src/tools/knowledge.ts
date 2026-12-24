/**
 * Federated GraphRAG knowledge search tool (CD-ONTO-14).
 * Thin forward to POST /tools/knowledge.search on ukar-core.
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

/** Number of tools registered by registerKnowledgeTools. */
export const KNOWLEDGE_TOOL_COUNT = 1;

/** Registers knowledge.search on `server`. */
export function registerKnowledgeTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "knowledge.search",
    {
      description:
        "Search ontology, code, vault, kb, contracts, and oracle in parallel. " +
        "Fuses results with weighted RRF and expands 1 to 2 graph hops within max_tokens.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        query: z.string().describe("Search query text"),
        scope: z.enum(["workspace", "global", "all"]).optional().describe("Search scope filter"),
        namespaces: z.array(z.string()).optional().describe("Subset of namespaces to query"),
        kind: z.string().optional().describe("Optional entity or ontology kind filter"),
        capability: z.string().optional().describe("Optional capability ID filter"),
        max_hops: z.number().int().min(0).max(2).optional().describe("Graph expansion depth (0 to 2)"),
        k: z.number().int().positive().optional().describe("Maximum fused seed count"),
        max_tokens: z.number().int().positive().optional().describe("Maximum response token budget"),
        use_llm_rerank: z.boolean().optional().describe("Enable optional local LLM rerank"),
      },
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("knowledge.search", (input ?? {}) as Record<string, unknown>)),
  );
}
