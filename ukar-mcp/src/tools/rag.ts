/**
 * RAG MCP tool definitions — rag.index, rag.search, rag.vault-search,
 * rag.vault-reindex, rag.vault-reindex-status.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/rag/{rag,vault}.go:
 *   ragIndexReq       → { documents: Document[] }
 *   ragSearchReq      → { query: string, k: number, doc_class?: string }
 *   ragVaultSearchReq → { query: string, top_k: number, doc_class?: string }
 *   (rag.vault-reindex-status body) → { job_id: string }
 *
 * doc_class (CD-VAULT-CHUNKER-DOCCLASS / CT-CHUNKER-2) optionally narrows
 * results to one doc_class value; omitted = identical to pre-existing
 * behavior on both search tools.
 *
 * rag.vault-reindex-status (CD-VAULT-REINDEX-OBSERVABILITY / CT-REIDXOBS-1)
 * polls a reindex job started by rag.vault-reindex's full-walk (async) mode.
 * See its own description below for the false-fail caveat.
 *
 * Where Document mirrors domrag.Document (id, source?, text, metadata?).
 *
 * Zero business logic — each handler is a thin callTool forward.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

// ---------------------------------------------------------------------------
// Shared helper (mirrors the one in domainmap.ts — kept local to avoid coupling)
// ---------------------------------------------------------------------------

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

// ---------------------------------------------------------------------------
// Document schema — mirrors domrag.Document (rag.go ragIndexReq)
// ---------------------------------------------------------------------------

const documentSchema = z.object({
  id: z.string(),
  source: z.string().optional(),
  text: z.string(),
  metadata: z.record(z.string(), z.string()).optional(),
});

// ---------------------------------------------------------------------------
// Registration
// ---------------------------------------------------------------------------

/** Registers rag.index and rag.search on `server`. */
export function registerRagTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "rag.index",
    {
      description:
        "Chunks, embeds, and indexes a list of documents into the vector " +
        "store. Returns the count of documents submitted. " +
        "Each document requires an id and text; source and metadata are optional.",
      inputSchema: {
        documents: z.array(documentSchema),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.index", input)),
  );

  server.registerTool(
    "rag.search",
    {
      description:
        "Embeds query and returns the top-k most semantically similar " +
        "chunks from the indexed documents. k defaults to 10 when omitted. " +
        "Pass doc_class to filter by document classification (scope-doc, kb, " +
        "architecture, deploy, formal-spec, reference, note — the vault taxonomy " +
        "from CD-VAULT-CHUNKER-DOCCLASS). Only vault-namespace chunks carry " +
        "doc_class; a non-empty filter will not match code-namespace results. " +
        "Chunks indexed before doc_class existed are excluded when filtering.",
      inputSchema: {
        query: z.string(),
        k: z.number().int().positive().optional(),
        doc_class: z.string().optional().describe(
          "Optional doc_class equality filter (scope-doc | kb | architecture | deploy | formal-spec | reference | note).",
        ),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.search", input)),
  );

  // CT-CHUNKER-2: semantic search scoped to the vault namespace, with the
  // same optional doc_class filter as rag.search.
  server.registerTool(
    "rag.vault-search",
    {
      description:
        "Embeds query and returns the top_k most semantically similar chunks " +
        "from the vault namespace (Obsidian vault docs) of the caller's " +
        "workspace. top_k defaults to 5 when omitted. Pass doc_class to filter " +
        "by document classification (scope-doc, kb, architecture, deploy, " +
        "formal-spec, reference, note — CD-VAULT-CHUNKER-DOCCLASS). Chunks " +
        "indexed before doc_class existed are excluded when filtering.",
      inputSchema: {
        query: z.string(),
        top_k: z.number().int().positive().optional().describe("Top-k results (default 5)."),
        doc_class: z.string().optional().describe(
          "Optional doc_class equality filter (scope-doc | kb | architecture | deploy | formal-spec | reference | note).",
        ),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.vault-search", input)),
  );

// CD-909: trigger vault walk + reindex via ukar-core subprocess.
  server.registerTool(
    "rag.vault-reindex",
    {
      description:
        "Trigger a vault RAG reindex — walks obsidian-vault/**/*.md and indexes into " +
        "namespace=vault. Omit files for a full reindex (async — returns 202 " +
        "{job_id, status: 'running', workspace_id}; poll with rag.vault-reindex-status). " +
        "Pass files for a delta reindex (synchronous — returns 200 {indexed, workspace_id, " +
        "output} directly, no job_id). See: vault://KB/a2a-message-envelope.",
      inputSchema: {
        files: z
          .array(z.string())
          .optional()
          .describe("Vault-relative paths for delta reindex (omit for full walk)"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.vault-reindex", input)),
  );

  // CD-VAULT-REINDEX-OBSERVABILITY / CT-REIDXOBS-1: poll the job_id returned
  // by rag.vault-reindex's full-walk (async) mode.
  server.registerTool(
    "rag.vault-reindex-status",
    {
      description:
        "Poll a vault reindex job by job_id (returned by rag.vault-reindex's full-walk, " +
        "async mode — delta reindexes are synchronous and have no job_id to poll). Returns " +
        "{job_id, status: 'running'|'done'|'failed', indexed, error?}. 404 if job_id is unknown. " +
        "IMPORTANT: status is not a fully reliable success signal. A known false-fail exists " +
        "(CD-VAULT-REINDEX-JOB-FALSE-FAIL). The job reports 'failed' even though indexing " +
        "actually completed. The walker's exit code and its indexing work are not perfectly " +
        "correlated. The RELIABLE way to confirm a document was indexed is to query its " +
        "content. Use rag.vault-search (semantic) or vault.search (text/regex) for the " +
        "specific document you expect. Never trust job status alone as proof of success.",
      inputSchema: {
        job_id: z.string().describe("Job ID returned by rag.vault-reindex's full-walk (async) mode."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("rag.vault-reindex-status", input)),
  );
}

/** Total number of RAG tools registered by registerRagTools. */
export const RAG_TOOL_COUNT = 5;
