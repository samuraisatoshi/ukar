/**
 * runbook authoring tools (EP-116) — the AGENT authors runbooks via MCP; the
 * HUMAN executes them via ukar-cli. Only authoring/inspection tools are exposed
 * here; `runbook run` is intentionally NOT an MCP tool (it runs under the
 * human's authority in their shell).
 *
 * Tools (8):
 *   runbook.register   — upsert a runbook (versioned)
 *   runbook.list       — list runbooks in the workspace
 *   runbook.show       — fetch one runbook by id
 *   runbook.deactivate — soft-delete a runbook
 *   runbook.runs       — list execution audit records
 *   runbook.types      — list canonical runbook types + usage
 *   runbook.prune      — clean up disposable (one-shot) runbooks
 *   runbook.delete     — physically delete a single runbook (hard)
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
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export const RUNBOOK_TOOL_COUNT = 10;

const stepSchema = z.object({
  command: z.string().min(1).describe("Shell command for this step"),
  target: z.enum(["local", "core"]).describe("local = user's shell (env/ADC); core = ukar-core headless"),
  description: z.string().optional().describe("Human-readable step description"),
  interactive: z.boolean().optional().describe("Run via pty (requires timeout_sec > 0)"),
  confirm: z.boolean().optional().describe("Pause for human confirmation before running"),
  timeout_sec: z.number().int().min(1).optional().describe("Per-step timeout (mandatory when interactive)"),
  requires: z.array(z.string()).optional().describe("Required params/env keys"),
  expected: z.string().optional().describe("Expected output marker"),
  prompts: z
    .array(
      z.object({
        match: z.string().describe("Substring to wait for on the pty"),
        respond: z.string().optional().describe("Text to inject when matched"),
        ask_user: z.boolean().optional().describe("Ask the human instead of auto-responding"),
      }),
    )
    .optional()
    .describe("Interactive prompt handlers (pty)"),
});

const chainLinkSchema = z.object({
  runbook_id: z.string().min(1).describe("Runbook id to run next"),
  when: z
    .enum(["on_success", "on_failure", "always"])
    .describe("Condition on the current runbook's outcome that triggers this link"),
});

export function registerRunbookTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "runbook.register",
    {
      description:
        "Author (upsert, versioned) a runbook — a named command sequence the HUMAN executes via ukar-cli. Steps declare target (local|core). Interactive steps require timeout_sec > 0. The agent authors here; it does NOT execute (execution is ukar-cli, under the human's authority).",
      inputSchema: {
        id: z.string().min(1).describe("Runbook id (stable, kebab-case)"),
        title: z.string().min(1).describe("Human-readable title"),
        description: z.string().optional().describe("What the runbook does"),
        type: z
          .string()
          .optional()
          .describe("Canonical runbook type, e.g. 'workspace-reusable' (see runbook.types). Empty = untyped."),
        workspace_id: z.string().optional().describe("Workspace (defaults to X-Ukar-Workspace)"),
        steps: z.array(stepSchema).min(1).describe("Ordered steps"),
        chain: z
          .array(chainLinkSchema)
          .optional()
          .describe("Follow-up runbooks by outcome (workflow chaining); ukar-cli runs each when its 'when' matches."),
      },
    },
    fwd("runbook.register"),
  );

  server.registerTool(
    "runbook.list",
    {
      description: "List runbooks in the workspace. Returns {runbooks, count}.",
      inputSchema: {
        workspace_id: z.string().optional(),
        active_only: z.boolean().optional().describe("Only active runbooks (default true)"),
        type: z.string().optional().describe("Filter by canonical type (see runbook.types)"),
      },
    },
    fwd("runbook.list"),
  );

  server.registerTool(
    "runbook.show",
    {
      description: "Fetch one runbook by id (with its steps). 404 if not found.",
      inputSchema: {
        id: z.string().min(1),
        workspace_id: z.string().optional(),
      },
    },
    fwd("runbook.show"),
  );

  server.registerTool(
    "runbook.export",
    {
      description:
        "Export runbook definitions (steps + type + chain, no run history) as a portable bundle {version, runbooks} for seeding another workspace, versioning in a repo, or sharing. Filter by ids and/or type; export all when ids is empty. redact (default true) masks secret-looking text (tokens, keys, PEM, PII) in commands/descriptions.",
      inputSchema: {
        workspace_id: z.string().optional(),
        ids: z.array(z.string()).optional().describe("Specific runbook ids; empty = all"),
        type: z.string().optional().describe("Filter by canonical type"),
        redact: z.boolean().optional().describe("Mask secret-looking text (default true)"),
      },
    },
    fwd("runbook.export"),
  );

  server.registerTool(
    "runbook.import",
    {
      description:
        "Import a bundle produced by runbook.export into the target workspace. Idempotent (upsert, versioned); two-phase so cross-referencing chains resolve regardless of order. Returns {imported, chain_applied, dangling_chain, skipped, warnings}. A chain target absent from both the bundle and the workspace is reported as dangling (the runbook is still imported without that chain).",
      inputSchema: {
        workspace_id: z.string().optional(),
        bundle: z
          .object({
            version: z.string().optional(),
            runbooks: z.array(z.record(z.string(), z.any())),
          })
          .describe("Bundle from runbook.export"),
      },
    },
    fwd("runbook.import"),
  );

  server.registerTool(
    "runbook.deactivate",
    {
      description: "Soft-delete (deactivate) a runbook by id.",
      inputSchema: {
        id: z.string().min(1),
        workspace_id: z.string().optional(),
      },
    },
    fwd("runbook.deactivate"),
  );

  server.registerTool(
    "runbook.runs",
    {
      description: "List execution audit records (RunRecords). Returns {runs, count}. Secrets are masked as [MASKED] by ukar-cli before persistence.",
      inputSchema: {
        workspace_id: z.string().optional(),
        runbook_id: z.string().optional().describe("Filter by runbook id"),
        limit: z.number().int().min(1).max(200).optional().describe("Max records (default 50)"),
      },
    },
    fwd("runbook.runs"),
  );

  server.registerTool(
    "runbook.types",
    {
      description:
        "List the canonical runbook types and their usage descriptions. Use to pick a 'type' when authoring a runbook, or to discover how runbooks are classified. Returns {types, count}.",
      inputSchema: {},
    },
    fwd("runbook.types"),
  );

  server.registerTool(
    "runbook.prune",
    {
      description:
        "Clean up disposable (one-shot) runbooks: prunes those of the given type that were already executed OR are older than older_than_days. Default deactivates (soft, reversible); hard=true deletes them physically. workspace-reusable runbooks are never touched. Returns {pruned, count, mode}.",
      inputSchema: {
        workspace_id: z.string().optional(),
        type: z.string().optional().describe("Type gate for candidates (default 'one-shot')"),
        older_than_days: z.number().int().min(1).optional().describe("Age threshold for never-run runbooks (default 7)"),
        hard: z.boolean().optional().describe("Physically delete instead of deactivate (soft)"),
      },
    },
    fwd("runbook.prune"),
  );

  server.registerTool(
    "runbook.delete",
    {
      description:
        "Physically delete a single runbook by id (hard, irreversible). Unlike runbook.deactivate (soft), the definition is removed. For bulk cleanup of disposables prefer runbook.prune. Returns {ack, id, deleted}.",
      inputSchema: {
        id: z.string().min(1),
        workspace_id: z.string().optional(),
      },
    },
    fwd("runbook.delete"),
  );
}
