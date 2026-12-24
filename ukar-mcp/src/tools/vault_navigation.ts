/**
 * Vault Navigation MCP tool definitions — forwards to ukar-core vault.inspect / vault.manage,
 * the vault_compress surface (sync + async, CT-COMPRESS-2/CT-COMPRESS-3), and the
 * vault_dedup surface (CT-DEDUP-3 / CT-DEDUPFIX-2).
 *
 * Tools (10):
 *   vault.inspect               — no-arg vault overview: folder list + document counts
 *   vault.manage                — block navigation: list headings or read a specific block (optional Ollama summary)
 *   vault.compress-folder       — synchronous batch compress (CT-COMPRESS-2, unchanged)
 *   vault.compress-async        — submit an async compress job (S1 deterministic + S2 LLM), returns job_id
 *   vault.compress-async-status — poll job progress / full proposal (items with evidence) by job_id or folder
 *   vault.compress-apply        — apply a computed proposal (propose-then-apply; requires confirm=true)
 *   vault.dedup-async           — submit an async duplicate-detection batch (ANN candidates + structural
 *                                 confirmation + LLM judge on the residual), returns job_id
 *   vault.dedup-status          — poll batch progress / proposal report (pairs with evidence)
 *   vault.dedup-apply           — apply decided proposals (propose-then-apply; requires confirm=true;
 *                                 never deletes a file — drop/merge become a tombstone, git-backed up
 *                                 per file immediately before it is overwritten)
 *   vault.dedup-cancel          — cancel a running vault_dedup batch (CT-DEDUPFIX-2); progress and any
 *                                 proposals already computed/judged before cancellation are preserved
 *                                 and stay retrievable via vault.dedup-status
 *
 * Async schemas mirror the request DTOs in
 * internal/infra/httpapi/vault/vaultcompressasync.go:
 *   vaultCompressAsyncReq       → { folder: string }
 *   vaultCompressAsyncStatusReq → { job_id?: string, folder?: string } (at least one required)
 *   vaultCompressApplyReq       → { job_id: string, confirm: boolean }
 *
 * and internal/infra/httpapi/vault/vaultdedup_async.go — NOTE the actual Go
 * route is "vault.dedup-status" (not "-async-status"):
 *   vaultDedupAsyncReq  → { workspace_id: string, judge_concurrency?: number } (1-8; CT-DEDUPFIX-2)
 *   vaultDedupStatusReq → { job_id?: string, workspace_id?: string } (at least one required)
 *   vaultDedupApplyReq  → { job_id: string, confirm: boolean }
 *   vaultDedupCancelReq → { job_id: string }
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

/** Number of tools registered by registerVaultNavigationTools. */
export const VAULT_NAVIGATION_TOOL_COUNT = 10;

/** Registers vault.inspect, vault.manage, vault.compress-folder, the async
 * vault_compress surface (vault.compress-async/-status/-apply), and the async
 * vault_dedup surface (vault.dedup-async/-status/-apply/-cancel) on `server`. */
export function registerVaultNavigationTools(
  server: McpServer,
  client: CoreClient,
): void {
  const wsField = z
    .string()
    .optional()
    .describe("Target workspace ID (optional; overrides session workspace).");

  server.registerTool(
    "vault.inspect",
    {
      description:
        "Return a structural overview of the vault: folder list with document counts and total doc count. " +
        "No arguments required — useful as a zero-context starting point for vault navigation.",
      inputSchema: z.object({
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.inspect", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.manage",
    {
      description:
        "Block-level navigation for a vault document. " +
        "action=list-blocks (default) returns all headings. " +
        "action=read returns the content of a specific heading block.",
      inputSchema: z.object({
        path: z.string().describe("Relative vault document path (e.g. 12-Scope-Docs/CD-173-vault-navigation.md)."),
        action: z.enum(["list-blocks", "read"]).optional().describe("Navigation action (default: list-blocks)."),
        block: z.string().optional().describe("Heading path for action=read (e.g. 'Scope' or 'Scope > Details')."),
        ollama_model: z.string().optional().describe("Reserved for future Ollama summarisation — accepted but not yet used."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.manage", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.compress-folder",
    {
      description:
        "Batch-compress all .md documents in a vault folder using Ollama. " +
        "dry_run=true (default) reports candidates without writing. " +
        "When dry_run=false, writes an Ollama summary as a ## Summary section in each document.",
      inputSchema: z.object({
        folder: z.string().describe("Vault folder path to compress (e.g. '12-Scope-Docs')."),
        dry_run: z.boolean().optional().describe("If true (default), only report candidates without writing."),
        ollama_model: z.string().optional().describe("Ollama model override for summarisation."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.compress-folder", (input ?? {}) as Record<string, unknown>)),
);

  // CT-COMPRESS-3: async vault_compress surface (S1 deterministic + S2 LLM),
  // propose-then-apply. Fully separate from the sync vault.compress-folder above.
  server.registerTool(
    "vault.compress-async",
    {
      description:
        "Start an async vault_compress job for folder: S1 (deterministic structural " +
        "analysis) followed by S2 (LLM-assisted proposal). Returns immediately with the " +
        "job view ({job_id, folder, status, docs}); poll with vault.compress-async-status.",
      inputSchema: z.object({
        folder: z.string().describe("Vault folder path to compress (e.g. '12-Scope-Docs')."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.compress-async", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.compress-async-status",
    {
      description:
        "Poll an async vault_compress job by job_id or folder. Returns the job view: " +
        "{job_id, folder, status, docs[]}. Each doc has `{path, card_id?, status, items[]}`. " +
        "Each item carries `{heading, start_line, end_line, reason, text, replacement?, " +
        "evidence: {card_id, matched_criterion?, overlap_score, rationale?}}`. The evidence " +
        "field shows why that section was flagged for compression. 404 when no matching job exists.",
      inputSchema: z.object({
        job_id: z.string().optional().describe("Job ID returned by vault.compress-async."),
        folder: z.string().optional().describe("Vault folder path (alternative lookup key to job_id)."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.compress-async-status", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.compress-apply",
    {
      description:
        "Apply a computed vault_compress proposal (propose-then-apply — call " +
        "vault.compress-async-status first to review items/evidence). REQUIRES confirm=true; " +
        "omitting it or passing false returns 422 without writing anything. A git backup is " +
        "taken per document before any write. Returns {job_id, docs: [{path, applied, " +
        "items_applied, error?}]}. 404 if job_id is unknown; 409 if the job hasn't finished yet.",
      inputSchema: z.object({
        job_id: z.string().describe("Job ID returned by vault.compress-async."),
        confirm: z.boolean().describe("Must be true to apply — safety gate against accidental writes."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.compress-apply", (input ?? {}) as Record<string, unknown>)),
);

  // CT-DEDUP-3: async vault_dedup surface (ANN candidates + structural
  // confirmation + LLM judge on the residual), propose-then-apply. Fully
  // separate job pipeline from vault_compress above.
  server.registerTool(
    "vault.dedup-async",
    {
      description:
        "Start (or report the already-running) async vault_dedup batch for a workspace. " +
        "The batch does ANN candidate generation and structural confirmation. " +
        "Then an LLM judge runs over the residual pairs that need judgment. Returns {workspace_id, job_id, status} where " +
        "status is 'started' for a new batch or 'running' if one was already active.",
      inputSchema: z.object({
        workspace_id: z.string().describe("Workspace ID to scan for duplicate vault documents."),
        judge_concurrency: z
          .number()
          .int()
          .min(1)
          .max(8)
          .optional()
          .describe(
              "Optional override for how many needs_judgment pairs are judged concurrently " +
              "(default 2, max 8; CT-DEDUPFIX-2). Before this cap, concurrency 8 saturated the " +
              "shared local Ollama instance. It also stalled unrelated tasks from other sessions. " +
              "Omit to use the server default; out of [1,8] returns 400.",
          ),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.dedup-async", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.dedup-status",
    {
      description:
        "Poll an async vault_dedup batch by job_id or workspace_id. Returns " +
        "{job_id, workspace_id, status, progress: {chunks_scanned, docs_scanned}, proposals[], " +
        "error?, started_at, finished_at?}. Each proposal is a candidate duplicate pair: " +
        "{doc_a, doc_b, source_a?, source_b?, sinal_estrutural?, score_embedding, " +
        "secoes_coincidentes[], acao_sugerida? (keep|merge|drop), rationale, needs_judgment, " +
        "seed_excerpt?, candidate_excerpt?} — the evidence behind the suggested action. " +
        "404 when no matching job exists.",
      inputSchema: z.object({
        job_id: z.string().optional().describe("Job ID returned by vault.dedup-async."),
        workspace_id: z.string().optional().describe("Workspace ID (alternative lookup key to job_id)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.dedup-status", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.dedup-apply",
    {
      description:
        "Apply the decided proposals of a vault_dedup batch (propose-then-apply — call " +
        "vault.dedup-status first to review pairs/evidence). REQUIRES confirm=true; omitting " +
        "it or passing false returns 422 without writing anything. NEVER deletes a file. " +
        "The 'drop' action replaces doc_b's content with a tombstone note pointing at doc_a. The 'merge' action " +
        "appends doc_b's content into doc_a under a marker, then tombstones doc_b. Every file " +
        "is git-backed-up immediately before it is overwritten. The backup is one commit per path, right " +
        "before that path's write. It is never one upfront commit for the whole batch. So every " +
        "apply is trivially revertible via git. Pairs still needing judgment, action=keep, or " +
        "with no resolvable file path are skipped (never treated as an error). Returns " +
        "{job_id, applied, skipped, results: [{doc_a, doc_b, action, status: applied|skipped|error, error?}]}. " +
        "404 if job_id is unknown.",
      inputSchema: z.object({
        job_id: z.string().describe("Job ID returned by vault.dedup-async."),
        confirm: z.boolean().describe("Must be true to apply — safety gate against accidental writes."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.dedup-apply", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "vault.dedup-cancel",
    {
      description:
        "Request cancellation of a running vault_dedup batch (CT-DEDUPFIX-2) — e.g. if it is " +
        "saturating the shared local Ollama instance and stalling other work. Idempotent: " +
        "cancelling an already-finished batch is a harmless no-op reflecting its actual status. " +
        "Progress scanned so far and any proposals already computed/judged before cancellation " +
        "took effect are preserved and remain retrievable via vault.dedup-status. Returns the " +
        "same shape as vault.dedup-status, with status='cancelled' once it takes effect. " +
        "404 if job_id is unknown.",
      inputSchema: z.object({
        job_id: z.string().describe("Job ID returned by vault.dedup-async."),
        workspace_id: wsField,
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("vault.dedup-cancel", (input ?? {}) as Record<string, unknown>)),
  );
}
