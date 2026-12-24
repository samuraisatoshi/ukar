/**
 * Environment MCP tool definitions — forward to ukar-core /tools/environment.*.
 *
 * Tools (4):
 *   environment.registry-list/reap/claim/release — durable control plane (EP-121 W7).
 *   The registry survives ukar-core restarts, so after a restart an agent can discover
 *   which worktree environments exist, whose they are, their purpose/age, and whether
 *   they are orphaned (registry-list reconciles against live git worktrees), then
 *   reuse or reap them.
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

/** Number of tools registered by registerEnvironmentTools. */
export const ENVIRONMENT_TOOL_COUNT = 4;

/** Registers the environment.registry-* tools on `server`. */
export function registerEnvironmentTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "environment.registry-list",
    {
      description:
        "List the durable environment registry (EP-121 W7 control plane) — the UKAR-semantic view of provisioned worktree environments that survives ukar-core restart. Run this first after a restart to see what exists, whose it is (owner/owner_kind), its purpose/card, age, and state. By default it reconciles against live git worktrees. It marks rows with no live worktree as `orphan`. It returns live worktrees with no row as `untracked`. Filter by owner/state/min_age_minutes; scoped to the session workspace (X-Ukar-Workspace).",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Workspace to list (defaults to the session workspace)."),
        owner: z.string().optional().describe("Filter to environments owned by this session/alias."),
        state: z
          .enum(["active", "idle", "orphan", "released"])
          .optional()
          .describe("Filter by effective state."),
        min_age_minutes: z.number().optional().describe("Only environments untouched for at least this many minutes."),
        reconcile: z.boolean().optional().describe("Reconcile against the live runtime before listing (default true)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("environment.registry-list", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "environment.registry-reap",
    {
      description:
        "Garbage-collect stale environment registry rows (EP-121 W7). By default reaps `orphan` and `released` rows for the session workspace; pass states/older_than_minutes to narrow. Reaping removes the durable row only — run worktree.manage first to remove a live worktree. Absorbs the environment GC (CD-1256).",
      inputSchema: z.object({
        workspace_id: z.string().optional().describe("Workspace to reap (defaults to the session workspace)."),
        states: z
          .array(z.enum(["active", "idle", "orphan", "released"]))
          .optional()
          .describe("States to reap (default: orphan + released)."),
        older_than_minutes: z.number().optional().describe("Only reap rows untouched for at least this many minutes."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("environment.registry-reap", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "environment.registry-claim",
    {
      description:
        "Reassign ownership of a registered environment (EP-121 W7) — e.g. an agent adopting an orphan it wants to reuse after a restart. Refreshes last_seen. 404 when env_id is unknown.",
      inputSchema: z.object({
        env_id: z.string().describe("Environment id to claim."),
        owner: z.string().describe("New owner (session id/alias)."),
        owner_kind: z.string().optional().describe("Owner kind (dispatch|swarm|manual)."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("environment.registry-claim", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "environment.registry-release",
    {
      description:
        "Drop a single environment registry row (EP-121 W7). Idempotent. Removes only the durable row — remove a live worktree with worktree.manage first.",
      inputSchema: z.object({
        env_id: z.string().describe("Environment id to release from the registry."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("environment.registry-release", (input ?? {}) as Record<string, unknown>)),
  );
}
