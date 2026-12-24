/**
 * Domain-root MCP tool definitions (EP-DOMAINMAP-MULTI-ROOT): roots-add,
 * roots-list, roots-remove, analyze-all, analyze-all-async, analyze-all-status,
 * prune-orphan-scopes, reset (selector-aware) and purge-ghost-vectors.
 * Split out of domainmap.ts (round-3 review of CD-DOMAINMAP-ANALYZE-CALLER-PARITY,
 * Major #2) to keep the 550-LOC guardrail headroom instead of sitting over the
 * ceiling. analyze-all-async/-status (CD-DOMAINMAP-ANALYZE-ALL-ASYNC) are the
 * async counterpart to analyze-all, mirroring domainmap.analyze-async/-status
 * (CD-726) for the all-roots case — analyze-all itself is unchanged.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Lifts a CoreResult into the MCP CallToolResult shape. */
function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers the 9 domain-root tools on `server`. */
export function registerDomainMapRootsTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "domainmap.roots-add",
    {
      description:
        "Registers a named domain-root for the workspace (EP-DOMAINMAP-MULTI-ROOT): " +
        "a monorepo folder that domainmap.analyze can later target via root_name " +
        "instead of a raw path. name must not contain '/' or '..'.",
      inputSchema: {
        workspace_id: z.string(),
        name: z.string(),
        path: z.string().describe("Absolute path to the domain-root directory. The path must be an existing directory inside the server's configured analyze base (or the workspace's own directory). The server rejects an out-of-base or nonexistent path with 400 (CD-DOMAINMAP-ROOTS-HARDENING)."),
        language: z.string().optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.roots-add", input)),
  );

  server.registerTool(
    "domainmap.roots-list",
    {
      description: "Lists all named domain-roots registered for the workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.roots-list", input)),
  );

  server.registerTool(
    "domainmap.roots-remove",
    {
      description: "Removes a named domain-root previously registered via domainmap.roots-add.",
      inputSchema: {
        workspace_id: z.string(),
        name: z.string(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.roots-remove", input)),
  );

  server.registerTool(
    "domainmap.analyze-all",
    {
      description:
        "Analyzes every domain-root registered for the workspace (EP-DOMAINMAP-MULTI-ROOT) " +
        "in one call, optionally across multiple modes. Resolves the common need to " +
        "generate all map types in one pass instead of calling domainmap.analyze once " +
        "per root. A failure analyzing one root does not abort the others — the response " +
        "reports success/error per (root, mode) combination. " +
        "modes: array of 'syntax'/'type_check', defaults to ['syntax'] when omitted.",
      inputSchema: {
        workspace_id: z.string(),
        modes: z.array(z.string()).optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze-all", input)),
  );

  server.registerTool(
    "domainmap.analyze-all-async",
    {
      description:
        "Starts a background batch that analyzes every domain-root registered for the workspace " +
        "(EP-DOMAINMAP-MULTI-ROOT). It returns IMMEDIATELY with `{workspace_id, job_id, status}`. " +
        "It does NOT block until every root finishes. Use for large/multi-root workspaces where the " +
        "synchronous domainmap.analyze-all would exceed the fetch timeout. Roots are analyzed " +
        "sequentially in the background, same order and failure-isolation semantics as " +
        "domainmap.analyze-all: one root failing does not abort the others. " +
        "status='started' means a new batch was enqueued; status='running' means a batch was " +
        "already active for this workspace (idempotent, same job_id returned). " +
        "Only one analyze-all batch runs at a time across ALL workspaces. " +
        "The server refuses a start that would create a second batch with HTTP 429. " +
        "The response has a Retry-After header and the body `{error, workspace_id, retry_after_seconds}`. " +
        "The tool never returns an empty job_id, so retry later. " +
        "Poll with domainmap.analyze-all-status using the returned job_id. " +
        "modes: array of 'syntax'/'type_check', defaults to ['syntax'] when omitted.",
      inputSchema: {
        workspace_id: z.string(),
        modes: z.array(z.string()).optional(),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze-all-async", input)),
  );

  server.registerTool(
    "domainmap.analyze-all-status",
    {
      description:
        "Polls the status of a background analyze-all batch. At least one of workspace_id or " +
        "job_id must be provided; when both are given job_id takes precedence. " +
        "Returns {job_id, workspace_id, status, results, started_at, finished_at?} where status is " +
        "one of: 'running' (in progress), 'done' (every root has been attempted). results is a " +
        "per-root array (same shape as domainmap.analyze-all's response) that fills in as each " +
        "root finishes — a mid-run poll sees partial progress, not all-or-nothing. " +
        "Returns 404 when no batch matches the given criteria (workspace never analyzed or job_id " +
        "unknown). Use after domainmap.analyze-all-async to track progress without blocking.",
      inputSchema: {
        workspace_id: z
          .string()
          .optional()
          .describe("Workspace whose latest analyze-all batch to query"),
        job_id: z
          .string()
          .optional()
          .describe("Specific job ID returned by domainmap.analyze-all-async (takes precedence over workspace_id)"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.analyze-all-status", input)),
  );

  // Rules and decisions: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.
  server.registerTool(
    "domainmap.prune-orphan-scopes",
    {
      description:
        "Removes the stored domain-map layers (one per root, language and mode) of an orphan root. " +
        "A root is an orphan when it is no longer registered for the workspace and is not the workspace directory. " +
        "An example is the residue of removed roots or of agent worktree folders. PREVIEW BY DEFAULT: with apply omitted or false nothing is deleted and the " +
        "response lists exactly what apply=true would remove; pass apply=true to remove. It removes the entities " +
        "whose file only those layers list, the relations whose source entity is removed, and the layers' " +
        "bookkeeping. It keeps a file that a surviving layer also lists. A layer is BLOCKED (kept, listed under " +
        "blocked with the roots to re-analyze) while any surviving layer was analyzed no later than it. " +
        "Entities are keyed by name per workspace, and the last analysis wins the row. " +
        "A same-named entity of a live root could therefore still point at the blocked layer's files. Run domainmap.analyze-all-async, then " +
        "repeat. Never touches files on disk or other workspaces. An apply also purges the ghost vectors that the " +
        "removed entities leave (see domainmap.purge-ghost-vectors). If only that purge fails, the answer is " +
        "still 200 with purge_failed=true. The removal stays committed. All or nothing in one transaction; " +
        "safe to repeat. Returns {workspace_id, applied, layers:[{root, language, mode, files, entities, relations}], " +
        "blocked:[{root, language, mode, reanalyze:[{root, language, mode}]}], " +
        "totals:{layers, blocked, files, entities, relations}, note, vectors?, purge_failed?}. 404 = unknown workspace; " +
        "409 = an analysis of this workspace was writing, nothing was removed, retry shortly.",
      inputSchema: {
        workspace_id: z.string(),
        apply: z
          .boolean()
          .optional()
          .describe("true to delete; omitted or false only previews (default)."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.prune-orphan-scopes", input)),
  );

  // Rules and decisions: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.
  server.registerTool(
    "domainmap.reset",
    {
      description:
        "Deletes extracted entities and relations of a workspace, then purges the ghost vectors they leave. " +
        "WITHOUT a selector it resets the WHOLE workspace and executes immediately (idempotent; run " +
        "domainmap.analyze afterwards) and returns {reset, vectors?, purge_failed?, note?}. " +
        "WITH a selector, it resets only that root's stored layers through the same engine as domainmap.prune-orphan-scopes. " +
        "It PREVIEWS unless apply=true. " +
        "The selector is root (path of a registered root or the workspace directory) OR root_name (a registered name). " +
        "Pass exactly one of the two. Optional language and mode narrow the selection. " +
        "root_name inherits its registered language. " +
        "A layer is BLOCKED (kept, listed with the roots to re-analyze) while a surviving layer was analyzed no later than it. " +
        "Right after an analyze-all, only the root analyzed first is usually free to reset. Re-analyze the others first. " +
        "Any selector key, even an empty one, or apply makes the call scoped. " +
        "A scoped call needs root or root_name, else 400. So a stray key can never become a full reset. Scoped answers " +
        "with the prune shape {workspace_id, applied, layers, blocked, totals, note, vectors?, purge_failed?}. " +
        "If only the vector purge fails the answer is still 200 with purge_failed=true (the removal is " +
        "committed; run domainmap.purge-ghost-vectors). 400 = bad selector, 404 = unknown workspace or " +
        "unregistered root, 409 = an analysis was writing, nothing was removed.",
      inputSchema: {
        workspace_id: z.string(),
        root: z.string().optional(),
        root_name: z.string().optional(),
        language: z.string().optional(),
        mode: z.string().optional(),
        apply: z
          .boolean()
          .optional()
          .describe("scoped reset only: true to delete; omitted or false only previews."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.reset", input)),
  );

  // Rules and decisions: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.
  server.registerTool(
    "domainmap.purge-ghost-vectors",
    {
      description:
        "Removes GHOST vectors of the domain map. A ghost vector is a vector whose entity no longer exists in the workspace. " +
        "The tool covers both populations (the per-entity vectors and the chunked search corpus). They pile up when entities " +
        "disappear and take result slots of domainmap.query and domainmap.rag-search. PREVIEW BY DEFAULT: with " +
        "apply omitted or false nothing is deleted and the response counts what apply=true would remove; pass " +
        "apply=true to delete. Never touches vault, knowledge-base or tip vectors, or other workspaces' vectors. " +
        "Never touches vectors whose entity still exists or is waiting for its vector. Apply re-evaluates the rules when it runs. " +
        "It deletes in bounded batches and is safe to repeat. A client timeout does not cancel it. " +
        "The more=true value means the per-run cap was reached, so call again. domainmap.reset (full and scoped) and " +
        "domainmap.prune-orphan-scopes already run it after removing entities. " +
        "Returns {workspace_id, applied, entity_vectors, corpus_vectors, total, more, note}. " +
        "404 = unknown workspace.",
      inputSchema: {
        workspace_id: z.string(),
        apply: z
          .boolean()
          .optional()
          .describe("true to delete; omitted or false only previews (default)."),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("domainmap.purge-ghost-vectors", input)),
  );
}

