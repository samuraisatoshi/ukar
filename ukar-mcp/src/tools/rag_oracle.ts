/**
 * RAG Oracle MCP tool definitions — forwards to ukar-core rag.oracle-* and
 * oracle.* endpoints.
 *
 * Tools (11):
 *   rag.oracle-search       — semantic search over Oracle governance/pattern docs
 *   oracle.search-tools     — progressive tool discovery (name | name+description), EP-071 W1 CD-CODEEXEC-SEARCH-TOOLS
 *   rag.oracle-index        — index documents into the Oracle namespace
 *   oracle.reindex          — full rebuild of the Oracle namespace from docs/oracle-guides on disk
 *   oracle.reindex-status   — poll the outcome of the last oracle.reindex run
 *   oracle.coverage-audit   — set-diff between MCP tools actually exposed and tools documented in oracle guides
 *   oracle.gaps-report      — cluster oracle-search misses by similarity into a prioritized documentation-gap queue
 *   oracle.consult          — deterministic "what should a lost agent do next?" wizard (CT-CONSULT-3)
 *   oracle.stale-report     — needs_review queue of guides possibly stale after a handler commit (EP-106 Wave 4)
 *   oracle.stale-resolve    — mark a tool's guide back as ok once re-verified
 *   oracle.tool-error-report — frequency-ranked tool-execution error queue (CD-ORACLE-ERROR-CONSULT)
 *
 * oracle.stale-mark is deliberately NOT exposed here — it is an internal
 * endpoint called only by the scripts/oracle-stale-mark commit-hook bridge,
 * never by an agent (see internal/infra/httpapi/oracle_stale.go).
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

/** Number of tools registered by registerRagOracleTools. */
export const RAG_ORACLE_TOOL_COUNT = 11;


/** Registers rag.oracle-search and rag.oracle-index tools on `server`. */
export function registerRagOracleTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "rag.oracle-search",
    {
      description:
        "Search Oracle governance documentation via semantic search. Use to find tool usage guides, policies, workflows, architecture patterns, and quick-reference checklists.",
      inputSchema: z.object({
        query: z.string().describe("Tool usage or workflow search query."),
        top_k: z.number().int().min(1).max(20).optional().describe("Number of results (default 5)."),
        domain: z
          .enum(["tools", "governance", "workflows", "patterns", "quick_reference"])
          .optional()
          .describe("Filter by Oracle domain."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.oracle-search", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.search-tools",
    {
      description:
        "Progressive tool discovery (EP-071 W1, \"Code execution with MCP\" pattern). It returns a deduplicated list of real, callable tool names matching query. It does not load full tool definitions. Reuses rag.oracle-search's retrieval, reshaped into a lean per-tool list (a tool can own multiple oracle chunks -- overview/parameters/errors/... -- all collapsed into one entry). detail=\"name\" (default) returns bare names; detail=\"name_description\" adds a one-sentence description each. Prefer this over rag.oracle-search/oracle.consult when you just need to know WHICH tool to call next, not its full documentation.",
      inputSchema: z.object({
        query: z.string().describe("Free-text intent or task description, e.g. \"block cardtask move with antagonist review\"."),
        detail: z.enum(["name", "name_description"]).optional().describe("Detail level (default name_description)."),
        limit: z.number().int().min(1).max(50).optional().describe("Max number of distinct tools to return (default 10)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.search-tools", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "rag.oracle-index",
    {
      description:
        "Index governance and pattern documents into the Oracle namespace for semantic retrieval.",
      inputSchema: z.object({
        documents: z
          .array(
            z.object({
              id: z.string().describe("Unique document ID."),
              source: z.string().optional().describe("Source locator (file path, URL)."),
              text: z.string().describe("Document text content."),
              metadata: z.record(z.string(), z.string()).optional().describe("Additional metadata key-value pairs."),
            }),
          )
          .min(1)
          .describe("Documents to index into the Oracle namespace."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.oracle-index", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.reindex",
    {
      description:
        "Full rebuild of the Oracle RAG namespace from docs/oracle-guides/*.md on disk. It audits each guide. It removes chunks for guides deleted from disk. It upserts current content for the rest. Use after editing an EXISTING oracle guide. The boot-time auto-index only runs once, and it skips whenever the namespace already has content. So the auto-index never picks up edits automatically. Runs asynchronously (returns immediately) — poll oracle.reindex-status for completion and the result summary.",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.reindex", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.reindex-status",
    {
      description:
        "Poll the outcome of the last oracle.reindex run: {running, last_finished?, last_error?, last_result?: {indexed_files, chunks_created, chunks_removed, violations_skipped}}.",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.reindex-status", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.coverage-audit",
    {
      description:
        "Set-diff between MCP tools actually exposed (ukar-mcp registerTool call sites) and tools documented in indexed oracle guides (related_tools frontmatter). Returns tools_total, tools_documentadas, cobertura_pct, tools_sem_guide[] (real tools no guide references), related_tools_mortos{guide→names} (stale/renamed references), and guides_fora_do_rag[] (guides excluded from the index by schema violations).",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.coverage-audit", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.gaps-report",
    {
      description:
        "Cluster oracle-search misses by embedding similarity into a prioritized documentation-gap queue. A miss is a query whose best score fell below threshold, or that returned nothing. The tool rag.oracle-search logs each miss into oracle_misses. Returns total_misses, total_clusters, and clusters[] ({representative_query, queries[], count, avg_best_score}) sorted by count descending — the top cluster is the question the oracle answers worst, most often.",
      inputSchema: z.object({}),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.gaps-report", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.consult",
    {
      description:
        "Deterministic \"what should a lost agent do next?\" wizard (CT-CONSULT-3): given a free-text intent, orchestrates oracle-search + tool-advisor + workspace kb/tip search + kanban next-step (ZERO LLM inference) into ONE dense operational briefing. Returns `{covered, proxima_acao?: {tool, exemplo_params}, racional?, erros_comuns?, alternativas?, fontes?, lifecycle?: {matched, card_id?, action?}}` when covered. Returns the honest `{covered:false, misses_registrado, sugestao:\"fallback humano\"}` shape when neither oracle-search nor tool-advisor has a good answer for the intent.",
      inputSchema: z.object({
        intent: z.string().describe("Free-text description of what the agent is trying to do or is stuck on."),
        workspace_id: z.string().optional().describe("Workspace ID — enables workspace KB/tip enrichment (optional)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.consult", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.stale-report",
    {
      description:
        "Needs_review queue of oracle guides possibly stale after a commit changed one of their documented tools' Go handlers (EP-106 Wave 4). Returns {entries: [{tool_name, guide_doc_ids[], last_commit_sha, last_commit_files[], marked_at}], total_needs_review} sorted most-recently-marked first. Marking itself is automatic (a git commit hook + scripts/oracle-stale-mark, out of scope for MCP) — this tool is read-only.",
      inputSchema: z.object({}),
    },
    async (): Promise<CallToolResult> =>
      toResult(await client.callToolGet("oracle.stale-report", {})),
  );

  server.registerTool(
    "oracle.stale-resolve",
    {
      description:
        "Marks a tool's oracle guide back as ok, once a human/pipeline has re-verified it still documents the tool correctly — drains it from oracle.stale-report's needs_review queue.",
      inputSchema: z.object({
        tool_name: z.string().describe("Tool name to mark ok (as it appears in oracle.stale-report entries)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.stale-resolve", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.tool-error-report",
    {
      description:
        "Aggregates recorded tool-execution errors (from the ToolErrorMiddleware) by tool_name/status_code — a prioritized-by-frequency failing-tools queue, paralleling oracle.gaps-report's role for search misses (CD-ORACLE-ERROR-CONSULT). Returns {total_errors, groups: [{tool_name, status_code, count}]} sorted most-frequent first.",
      inputSchema: z.object({}),
    },
    async (): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.tool-error-report", {})),
  );
}

