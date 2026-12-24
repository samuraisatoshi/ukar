/**
 * Envsnap MCP tool definitions — forwards POST /tools/envset-* to ukar-core.
 *
 * Tools (8):
 *   envset-create    — create or re-open an env config (idempotent)
 *   envset-snapshot  — capture a content-addressed snapshot of current vars
 *   envset-list      — cursor-paginated snapshot history for a config
 *   envset-get       — read a specific snapshot (sensitive keys masked)
 *   envset-delete    — soft-delete an env config (confirm:true required)
 *   envset-status    — drift detection vs baseline snapshot
 *   envset-merge     — merge source env vars into target (additive/selective/overwrite)
 *   envset-baseline  — set or clear the baseline snapshot (reason required)
 *
 * OWASP: no var values are ever returned by snapshot/merge responses.
 * Sensitive keys are masked to "***" in get/status/merge responses.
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

/** Number of tools registered by registerEnvSnapTools. */
export const ENVSNAP_TOOL_COUNT = 8;

/** Registers all envset-* tools on `server`. */
export function registerEnvSnapTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "envset-create",
    {
      description:
        "Create or re-open an environment config for a workspace. Idempotent: " +
        "returns already_existed:true if the config already exists under the same " +
        "workspace_id + name. Returns {config_id, workspace_id, name, environment, already_existed}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        name: z.string().describe("Config name (e.g. 'prod', 'staging')"),
        environment: z.string().optional().describe("Environment label (e.g. 'production')"),
      },
    },
    fwd("envset-create"),
  );

  server.registerTool(
    "envset-snapshot",
    {
      description:
        "Capture a content-addressed SHA-256 snapshot of the current env vars for a config. " +
        "Idempotent: same vars → same hash → already_existed:true. " +
        "Response never includes var values (SEC). " +
        "Returns {config_id, snapshot_hash, seq, key_count, already_existed, created_at}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Target env config ID"),
        vars: z
          .record(z.string(), z.string())
          .describe("Key-value env vars to snapshot"),
      },
    },
    fwd("envset-snapshot"),
  );

  server.registerTool(
    "envset-list",
    {
      description:
        "List snapshots for an env config, ordered by seq descending (newest first). " +
        "Supports cursor-based pagination. Returns {snapshots, next_cursor, has_more}. " +
        "Each snapshot includes {snapshot_hash, seq, key_count, is_baseline, created_at} — no var values.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Target env config ID"),
        limit: z
          .number()
          .int()
          .min(1)
          .max(100)
          .optional()
          .describe("Page size (default 20, max 100)"),
        cursor: z.string().optional().describe("Pagination cursor from a previous response"),
      },
    },
    fwd("envset-list"),
  );

  server.registerTool(
    "envset-get",
    {
      description:
        "Read a specific snapshot by hash. Sensitive keys (PASSWORD, SECRET, TOKEN, KEY, " +
        "CREDENTIAL, PRIVATE) are masked to '***'. " +
        "Returns {config_id, snapshot_hash, seq, vars, key_count, created_at}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Target env config ID"),
        snapshot_hash: z.string().describe("SHA-256 snapshot hash to retrieve"),
      },
    },
    fwd("envset-get"),
  );

  server.registerTool(
    "envset-delete",
    {
      description:
        "Soft-delete an env config (marks as deleted; snapshots are preserved for audit). " +
        "Requires confirm:true to prevent accidental deletion. " +
        "Returns {config_id, deleted_at}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Config ID to delete"),
        confirm: z
          .literal(true)
          .describe("Must be true to confirm deletion — prevents accidental deletes"),
      },
    },
    fwd("envset-delete"),
  );

  server.registerTool(
    "envset-status",
    {
      description:
        "Drift detection: compare the latest snapshot against the baseline. " +
        "Returns status: no_snapshots | no_baseline | baseline_gone | clean | drifted. " +
        "Drift report includes added/removed/changed keys; sensitive key values are masked. " +
        "Also supports history sub-mode: pass history:true to get paginated snapshot list.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Target env config ID"),
        history: z
          .boolean()
          .optional()
          .describe("If true, return snapshot history instead of drift status"),
        limit: z
          .number()
          .int()
          .min(1)
          .max(100)
          .optional()
          .describe("History page size (default 20)"),
        cursor: z.string().optional().describe("History pagination cursor"),
      },
    },
    fwd("envset-status"),
  );

  server.registerTool(
    "envset-merge",
    {
      description:
        "Merge source env vars into target config using a strategy. " +
        "Strategies: additive (keep target on conflict), selective (require resolutions for conflicts), " +
        "overwrite (source wins). Supports dry_run. Optimistic locking via expected_seq. " +
        "Response never includes var values (SEC). " +
        "Returns {new_snapshot_hash, seq, key_count, conflicts, dry_run, created_at}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        target_config_id: z.string().describe("Config ID to merge into"),
        source_config_id: z
          .string()
          .optional()
          .describe("Source config ID (defaults to target_config_id if omitted)"),
        source_hash: z.string().describe("Source snapshot hash to merge from"),
        strategy: z
          .enum(["additive", "selective", "overwrite"])
          .describe(
            "Merge strategy: additive keeps target on conflict, selective requires resolution, overwrite applies source",
          ),
        resolutions: z
          .record(z.string(), z.string())
          .optional()
          .describe("Conflict resolutions for selective strategy: {key: chosen_value}"),
        expected_seq: z
          .number()
          .int()
          .describe("Optimistic lock: current latest seq of target config (0 if no snapshots)"),
        dry_run: z
          .boolean()
          .optional()
          .describe("If true, preview merge result without persisting"),
      },
    },
    fwd("envset-merge"),
  );

  server.registerTool(
    "envset-baseline",
    {
      description:
        "Set or clear the baseline snapshot for an env config. " +
        "snapshot_hash=null clears the baseline. reason is required for audit trail. " +
        "snapshot_hash must belong to the specified config_id (422 if foreign). " +
        "Returns {config_id, new_baseline_hash, old_baseline_hash, updated_at}.",
      inputSchema: {
        workspace_id: z.string().describe("Owning workspace ID"),
        config_id: z.string().describe("Target env config ID"),
        snapshot_hash: z
          .string()
          .nullable()
          .describe("Hash to promote as baseline, or null to clear the baseline"),
        reason: z
          .string()
          .min(1)
          .describe("Required audit reason for this baseline change"),
      },
    },
    fwd("envset-baseline"),
  );
}
