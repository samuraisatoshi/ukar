/**
 * RAG Contract MCP tool definitions (EP-CONTRACT-GOV F1) — forwards to
 * ukar-core rag.contract-* endpoints. Dedicated namespace ("contracts") for
 * canonical contract documents, scoped per owner_workspace_id (unlike
 * oracle, which is global). contract.register already triggers reindexing
 * automatically on every change — rag.contract-index exists for manual
 * backfill/migration (e.g. importing pre-existing informal contracts).
 *
 * Tools (2):
 *   rag.contract-search — semantic search over a workspace's canonical contracts
 *   rag.contract-index  — index/reindex documents into the contracts namespace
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

/** Number of tools registered by registerRagContractTools. */
export const RAG_CONTRACT_TOOL_COUNT = 2;

/** Registers rag.contract-search and rag.contract-index tools on `server`. */
export function registerRagContractTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "rag.contract-search",
    {
      description:
        "Semantic search over canonical contracts (EP-CONTRACT-GOV) owned by a workspace. Every " +
        "chunk carries contract_id, contract_type, owner_workspace_id, status, current_version, " +
        "section_heading, and vault_path metadata. The current_version is always refreshed on the " +
        "contract's most recent registration, so a hit never points at a superseded version.",
      inputSchema: z.object({
        owner_workspace_id: z.string().describe("Workspace that owns the contracts to search."),
        query: z.string().describe("Search query."),
        top_k: z.number().int().min(1).max(20).optional().describe("Number of results (default 5)."),
        contract_id: z.string().optional().describe("Narrow the search to a single contract's chunks."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.contract-search", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.contract-index",
    {
      description:
        "Index or reindex canonical contract documents into the contracts namespace of a workspace. " +
        "contract.register already triggers this automatically on every change — use this tool " +
        "directly only for manual backfill (e.g. migrating pre-existing informal contracts).",
      inputSchema: z.object({
        owner_workspace_id: z.string().describe("Workspace that owns these contracts."),
        documents: z
          .array(
            z.object({
              id: z.string().describe("Contract ID (== vault_path)."),
              source: z.string().optional().describe("Source locator (vault path)."),
              text: z.string().describe("Full contract document text (H2-sectioned)."),
              metadata: z
                .record(z.string(), z.string())
                .optional()
                .describe("contract_id/contract_type/owner_workspace_id/status/current_version/vault_path."),
            }),
          )
          .min(1)
          .describe("Documents to index into the contracts namespace."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.contract-index", (input ?? {}) as Record<string, unknown>)),
  );
}
