/**
 * Domain-map MCP tool definitions — all 37 tools.
 *
 * Each tool mirrors the request DTO of the corresponding ukar-core HTTP handler
 * (Tier-A: domainmap.go, Tier-B: domainmap_tierb.go) and forwards the
 * zod-validated input directly to CoreClient.callTool. Zero business logic.
 *
 * Tool inventory (37):
 *  Tier-A (6): analyze, entity-list, where-is, query, impact, view
 *  Tier-B (15): dependents, implementors, cross-impact, conformance-check, gate-check,
 *    snapshot, baseline-report, card-context, context-brief, federate,
 *    contract-register, contract-list, views, view-get, entity-enrich
 *  RAG (4): rag-index, rag-index-status, rag-search, generate-ignore-file
 *  Async analyze (2): analyze-async, analyze-status
 *  Domain roots (9, EP-DOMAINMAP-MULTI-ROOT): roots-add, roots-list, roots-remove,
 *    analyze-all(-async/-status), prune-orphan-scopes (CD-DOMAINMAP-ORPHAN-SCOPE-GC),
 *    reset (selector-aware) and purge-ghost-vectors (CD-DOMAINMAP-RESET-SCOPED)
 *    — registered by registerDomainMapRootsTools (domainmap_roots.ts)
 *  Graph export (1, EP-DOMAINMAP-GRAPH-EXPORT): view-export — registered by
 *    registerDomainMapViewExportTools (domainmap_view_export.ts)
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";
import { registerDomainMapRootsTools } from "./domainmap_roots.js";
import { registerDomainMapViewExportTools } from "./domainmap_view_export.js";

// ---------------------------------------------------------------------------
// Shared helper: CoreResult → CallToolResult
// ---------------------------------------------------------------------------

/** Lifts a CoreResult into the MCP CallToolResult shape. */
function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

// ---------------------------------------------------------------------------
// Registration
// ---------------------------------------------------------------------------

/**
 * Registers all 31 domain-map tools on `server`. Each handler is a thin
 * forward: validate input via zod, call `client.callTool`, map result.
 */
export function registerDomainMapTools(
  server: McpServer,
  client: CoreClient,
): void {

  // ─── Tier-A ──────────────────────────────────────────────────────────────

  server.registerTool(
    "domainmap.analyze",
    {
      description:
        "Extracts code entities and relations from a workspace root, " +
        "enriches them semantically, persists them, and returns a snapshot. " +
        "root: omit to auto-resolve from the workspace's registered directory. " +
        "root_name: alternative to root — resolves a name registered via " +
        "domainmap.roots-add (EP-DOMAINMAP-MULTI-ROOT); ignored if root is set. " +
        "mode: 'syntax' (default) or 'type_check'. " +
        "language: filter to a single extractor (e.g. 'java', 'kotlin', 'swift', 'go', 'typescript'). Omit to extract all languages, or to use the root's registered language when resolved via root_name. A build with no cgo gives no Java calls.",
      inputSchema: {
        workspace_id: z.string(),
        root: z.string().optional(),
        root_name: z.string().optional(),
        mode: z.string().optional(),
        language: z.string().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze", input)),
  );

  registerDomainMapRootsTools(server, client);
  registerDomainMapViewExportTools(server, client);

  server.registerTool(
    "domainmap.entity-list",
    {
      description:
        "Lists all code entities (functions, types, interfaces, …) " +
        "persisted for the workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.entity-list", input)),
  );

  server.registerTool(
    "domainmap.where-is",
    {
      description:
        "Returns the source location (package, file, line) of a single " +
        "code entity identified by its fully-qualified name (FQN).",
      inputSchema: {
        workspace_id: z.string(),
        fqn: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.where-is", input)),
  );

  server.registerTool(
    "domainmap.query",
    {
      description:
        "Semantic search: embeds the query text and returns the top-k " +
        "most similar code entities from the workspace.",
      inputSchema: {
        workspace_id: z.string(),
        query: z.string(),
        k: z.number().int().positive().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.query", input)),
  );

  server.registerTool(
    "domainmap.impact",
    {
      description:
        "Graph traversal: returns all FQNs downstream of fqn up to " +
        "max_depth hops. kinds filters relation types (calls, imports, …).",
      inputSchema: {
        workspace_id: z.string(),
        fqn: z.string(),
        kinds: z.array(z.string()).optional(),
        max_depth: z.number().int().positive().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.impact", input)),
  );

  server.registerTool(
    "domainmap.dependents",
    {
      description:
        "Reverse graph traversal: returns all FQNs upstream of fqn " +
        "(consumers/dependents) up to max_depth hops. kinds filters " +
        "relation types (calls, imports, …).",
      inputSchema: {
        workspace_id: z.string(),
        fqn: z.string(),
        kinds: z.array(z.string()).optional(),
        max_depth: z.number().int().positive().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.dependents", input)),
  );

  server.registerTool(
    "domainmap.view",
    {
      description:
        "Executes a named domain-map view: fetches the saved query by name " +
        "and returns the matching entities.",
      inputSchema: {
        workspace_id: z.string(),
        name: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.view", input)),
  );

  // ─── Tier-B ──────────────────────────────────────────────────────────────

  server.registerTool(
    "domainmap.implementors",
    {
      description:
        "Returns all entities that implement interface_fqn. " +
        "Requires type_check extraction mode (409 if syntax mode was used).",
      inputSchema: {
        workspace_id: z.string(),
        interface_fqn: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.implementors", input)),
  );

  server.registerTool(
    "domainmap.cross-impact",
    {
      description:
        "Returns the intersection of the impact sets of fqn_a and fqn_b " +
        "(FQNs affected by both changes simultaneously).",
      inputSchema: {
        workspace_id: z.string(),
        fqn_a: z.string(),
        fqn_b: z.string(),
        kinds: z.array(z.string()).optional(),
        max_depth: z.number().int().positive().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.cross-impact", input)),
  );

  server.registerTool(
    "domainmap.conformance-check",
    {
      description:
        "Evaluates all registered contract rules for the workspace and " +
        "returns one result per rule (passed/violations).",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.conformance-check", input)),
  );

  server.registerTool(
    "domainmap.gate-check",
    {
      description:
        "Pipeline gate: returns {passed, results}. Use in CI to block " +
        "merges when conformance violations are present.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.gate-check", input)),
  );

  server.registerTool(
    "domainmap.snapshot",
    {
      description:
        "Returns the most recent extraction snapshot for the workspace " +
        "(entity/relation counts, created_at).",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.snapshot", input)),
  );

  server.registerTool(
    "domainmap.baseline-report",
    {
      description:
        "Compares the current snapshot against the snapshot identified by " +
        "baseline_id and returns entity/relation deltas.",
      inputSchema: {
        workspace_id: z.string(),
        baseline_id: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.baseline-report", input)),
  );

  server.registerTool(
    "domainmap.card-context",
    {
      description:
        "Returns entities whose source file is in the files list. " +
        "Use before generating a card to scope the domain context.",
      inputSchema: {
        workspace_id: z.string(),
        files: z.array(z.string()).optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.card-context", input)),
  );

  server.registerTool(
    "domainmap.context-brief",
    {
      description:
        "Returns a lightweight aggregate summary (entity counts, top " +
        "packages, relation breakdown) of the domain-map for a workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.context-brief", input)),
  );

  server.registerTool(
    "domainmap.federate",
    {
      description:
        "Federated cross-language extraction (future). Always returns 501 " +
        "in the current installation.",
      inputSchema: {
        workspace_id: z.string(),
        root: z.string().optional(),
        mode: z.string().optional(),
        language: z.string().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.federate", input)),
  );

  server.registerTool(
    "domainmap.contract-register",
    {
      description:
        "Registers a new conformance contract (interface obligation) " +
        "for the workspace.",
      inputSchema: {
        workspace_id: z.string(),
        id: z.string(),
        name: z.string(),
        interface_fqn: z.string(),
        metadata: z.record(z.string(), z.string()).optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.contract-register", input)),
  );

  server.registerTool(
    "domainmap.contract-list",
    {
      description: "Lists all conformance contracts registered for the workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.contract-list", input)),
  );

  server.registerTool(
    "domainmap.views",
    {
      description: "Lists all named domain-map views registered for the workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.views", input)),
  );

  server.registerTool(
    "domainmap.view-get",
    {
      description:
        "Returns the metadata (name, query) of a named view without " +
        "executing it. See domainmap.view to execute.",
      inputSchema: {
        workspace_id: z.string(),
        name: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.view-get", input)),
  );

  server.registerTool(
    "domainmap.entity-enrich",
    {
      description:
        "Re-extracts and re-enriches (embeds) a workspace. Alias for a " +
        "full re-analysis run. Same parameters as domainmap.analyze: " +
        "root: omit to auto-resolve from the workspace's registered directory. " +
        "root_name: alternative to root — resolves a name registered via " +
        "domainmap.roots-add; ignored if root is set. " +
        "mode: 'syntax' (default) or 'type_check'. " +
        "language: filter to a single extractor. Omit to extract all languages, or to use the root's registered language when resolved via root_name.",
      inputSchema: {
        workspace_id: z.string(),
        root: z.string().optional(),
        root_name: z.string().optional(),
        mode: z.string().optional(),
        language: z.string().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.entity-enrich", input)),
  );

  server.registerTool(
    "domainmap.rag-index",
    {
      description:
        "Triggers a background RAG/embedding reindex job for all CodeEntities in a workspace. " +
        "Returns IMMEDIATELY with {workspace_id, job_id, total_entities, status} — it does NOT " +
        "block until embedding completes. status='started' means a new job was enqueued; " +
        "status='running' means a job was already active for this workspace (idempotent, same job_id " +
        "returned). Poll progress with domainmap.rag-index-status using the returned job_id. " +
        "Rate limited to one full reindex per hour per workspace — a second call within the cooldown " +
        "window (after a completed job) returns REINDEX_RATE_LIMITED (429). Pass force=true to bypass " +
        "the cooldown (e.g. re-running right after an indexing-pipeline fix); force never bypasses the " +
        "already-running guard — a job already active for the workspace still returns the same job_id. " +
        "Each entity gets ONE bounded document (text <= 2048 runes, calls/called_by tags <= 1024 chars, cut with '(+N more)') tagged " +
        "domain_map=true, entity_id, workspace_id, doc_rev. The job skips entities that only a removable orphan layer owns. " +
        "After a complete run, the job deletes the chunks of vanished entities and of older document revisions. A failed cleanup fails the job and leaves the cooldown free.",
      inputSchema: {
        workspace_id: z.string().describe("Workspace to index"),
        force: z
          .boolean()
          .optional()
          .describe("Bypass the 1-hour cooldown (never the already-running guard). Default false."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.rag-index", input)),
  );

  server.registerTool(
    "domainmap.rag-index-status",
    {
      description:
        "Polls the status of a background RAG/embedding reindex job. At least one of workspace_id or " +
        "job_id must be provided; when both are given job_id takes precedence. " +
        "Returns `{job_id, workspace_id, status, indexed_count, total, skipped_orphan, deleted_stale, more_stale?, started_at, finished_at?, error?}`. " +
        "The status is one of: 'running' (in progress), 'done' (completed successfully), or 'failed' (terminal error). On 'failed', inspect the error field. A failed cleanup still reports its counters. " +
        "The total field counts the entities indexed. The skipped_orphan field counts the entities left out because only a removable orphan layer owns them. " +
        "The domainmap.prune-orphan-scopes tool removes their documents. The deleted_stale field counts the stale corpus chunks removed. The more_stale=true value means that the cleanup hit its cap. Run again. " +
        "Returns 404 when no job matches the given criteria (workspace never indexed or job_id unknown). " +
        "Use after domainmap.rag-index to track embedding progress without blocking.",
      inputSchema: {
        workspace_id: z
          .string()
          .optional()
          .describe("Workspace whose latest reindex job to query"),
        job_id: z
          .string()
          .optional()
          .describe("Specific job ID returned by domainmap.rag-index (takes precedence over workspace_id)"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.rag-index-status", input)),
  );

  server.registerTool(
    "domainmap.rag-search",
    {
      description:
        "Semantic similarity search over the indexed domainmap entity corpus. " +
        "Results are workspace-scoped inside the query (SEC-R03). The workspace is a non-overridable predicate that the query applies before the limit. A small workspace gets its own k nearest chunks, whatever the size of the other workspaces. " +
        "A workspace of up to 50,000 chunks is searched exactly; a larger one with the vector index (approximate: it may return fewer than k). " +
        "Query is sanitised: max 500 chars, control chars stripped, injection patterns rejected (422). " +
        "Empty query → 400. Returns {workspace_id, query, results: [{entity_id, workspace_id, content, score}]} " +
        "ordered by score descending. No matches → empty results list (not an error).",
      inputSchema: {
        workspace_id: z.string().describe("Workspace to search within"),
        query: z.string().min(1).describe("Natural-language search query (max 500 chars)"),
        k: z.number().int().min(1).max(50).optional().describe("Max results to return (default 10)"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.rag-search", input)),
  );

  server.registerTool(
    "domainmap.generate-ignore-file",
    {
      description:
        "Generates (or overwrites) a .domain-and-rag-ignore file in the workspace root. " +
        "The tool auto-detects the tech stack (Node, Go, Flutter, Gradle, Python, Rust, CMake) from " +
        "filesystem markers. It merges .gitignore directory patterns. It adds canonical " +
        "build/dependency dirs (node_modules, dist, .dart_tool, .gradle, target, etc.). " +
        "Returns {path, patterns, sources} listing every pattern and its origin.",
      inputSchema: {
        workspace_id: z.string().describe("Workspace ID to generate the ignore file for"),
        root: z.string().optional().describe("Override root directory (default: workspace directory). The path must resolve to an existing directory inside the server's configured analyze base (or the workspace's own directory). The server rejects an out-of-base or nonexistent path with 400."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.generate-ignore-file", input)),
  );

  server.registerTool(
    "domainmap.analyze-async",
    {
      description:
        "Starts a background analyze job for a workspace — returns IMMEDIATELY with " +
        "{workspace_id, job_id, status} and does NOT block until extraction completes. " +
        "Use for large repos (~7k+ entities) where the synchronous domainmap.analyze " +
        "would exceed the fetch timeout. " +
        "status='started' means a new job was enqueued; status='running' means a job was " +
        "already active for this workspace (idempotent, same job_id returned). " +
        "When the fleet cap on concurrent analyses is full, the server refuses a NEW job with HTTP 429. " +
        "The response has a Retry-After header and the body `{error, workspace_id, retry_after_seconds}`. The tool never returns an empty job_id, so retry later. " +
        "Poll with domainmap.analyze-status using the returned job_id. " +
        "Read results via domainmap.entity-list or domainmap.query after status=done. " +
        "root: omit to auto-resolve from the workspace's registered directory. " +
        "root_name: alternative to root — resolves a name registered via " +
        "domainmap.roots-add; ignored if root is set. " +
        "mode: 'syntax' (default) or 'type_check'. " +
        "language: filter to a single extractor (e.g. 'java', 'kotlin', 'swift', 'go', 'typescript'). Omit to extract all languages, or to use the root's registered language when resolved via root_name. A build with no cgo gives no Java calls.",
      inputSchema: {
        workspace_id: z.string().describe("Workspace to analyze"),
        root: z.string().optional().describe("Override root directory (default: workspace directory). The path must resolve to an existing directory inside the server's configured analyze base (or the workspace's own directory). The server rejects an out-of-base or nonexistent path with 400."),
        root_name: z.string().optional().describe("Alternative to root — resolves a name registered via domainmap.roots-add"),
        mode: z.string().optional().describe("Extraction mode: 'syntax' (default) or 'type_check'"),
        language: z.string().optional().describe("Filter to a single extractor language (e.g. 'go', 'typescript')"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze-async", input)),
  );


  server.registerTool(
    "domainmap.analyze-status",
    {
      description:
        "Polls the status of a background analyze job. At least one of workspace_id or " +
        "job_id must be provided; when both are given job_id takes precedence. " +
        "Returns `{job_id, workspace_id, status, entity_count, relation_count, started_at, finished_at?, error?}`. " +
        "The status is one of: 'running' (in progress), 'done' (completed successfully), " +
        "or 'failed' (terminal error). On 'failed', inspect the error field. " +
        "Returns 404 when no job matches the given criteria (workspace never analyzed or job_id unknown). " +
        "Use after domainmap.analyze-async to track progress without blocking.",
      inputSchema: {
        workspace_id: z
          .string()
          .optional()
          .describe("Workspace whose latest analyze job to query"),
        job_id: z
          .string()
          .optional()
          .describe("Specific job ID returned by domainmap.analyze-async (takes precedence over workspace_id)"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze-status", input)),
  );
}

/** Total number of domain-map tools registered by registerDomainMapTools. */
export const DOMAINMAP_TOOL_COUNT = 37;
