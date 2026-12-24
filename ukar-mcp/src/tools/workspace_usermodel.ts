/**
 * Workspace User-Model MCP tool definitions — forwards
 * POST /tools/workspace.user-model-* to ukar-core (EP-USER-MODEL-PORTABLE).
 *
 * Schemas mirror the request DTOs defined in
 * internal/infra/httpapi/workspace/usermodel.go. Zero business logic: each
 * handler is a thin callTool forward.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerWorkspaceUserModelTools. */
export const WORKSPACE_USERMODEL_TOOL_COUNT = 5;

const observationTypeEnum = z.enum([
  "preference",
  "correction",
  "confirmation",
  "expertise",
]);

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Registers all workspace user-model tools on `server`. */
export function registerWorkspaceUserModelTools(
  server: McpServer,
  client: CoreClient,
): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "workspace.user-model-observe",
    {
      description:
        "Record one append-only Observation about a user or workspace " +
        "(preference/correction/confirmation/expertise). Never reconciles " +
        "on its own — call workspace.user-model-reconcile separately. " +
        "workspace_id \"\" or omitted means global/cross-workspace.",
      inputSchema: {
        workspace_id: z.string().optional(),
        host_id: z.string(),
        topic: z.string(),
        type: observationTypeEnum,
        claim: z.string(),
        evidence: z.string().optional(),
        confidence: z.number().min(0).max(1).optional(),
      },
    },
    fwd("workspace.user-model-observe"),
  );

  server.registerTool(
    "workspace.user-model-list",
    {
      description:
        "List every active (non-superseded) Observation for a " +
        "(workspace_id, topic) partition — the current-state view.",
      inputSchema: {
        workspace_id: z.string().optional(),
        topic: z.string(),
      },
    },
    fwd("workspace.user-model-list"),
  );

  server.registerTool(
    "workspace.user-model-reconcile",
    {
      description:
        "Resolve conflicting Observations for a topic. The tool judges every active " +
        "Observation in the (workspace_id, topic) partition via a local " +
        "LLM. It keeps one winner and marks the rest Superseded. No-op if 0 " +
        "or 1 active Observation exists for the topic.",
      inputSchema: {
        workspace_id: z.string().optional(),
        topic: z.string(),
      },
    },
    fwd("workspace.user-model-reconcile"),
  );

  server.registerTool(
    "workspace.user-model-history",
    {
      description:
        "Full audit trail for a (workspace_id, topic) partition: every " +
        "Observation ever recorded, including superseded ones, oldest first.",
      inputSchema: {
        workspace_id: z.string().optional(),
        topic: z.string(),
      },
    },
    fwd("workspace.user-model-history"),
  );

  server.registerTool(
    "workspace.user-model-import-claude-memory",
    {
      description:
        "One-shot, read-only import of this Claude Code project's local " +
        "memory (~/.claude/projects/<sanitized-project_dir>/memory/*.md) " +
        "into the usermodel store — one Observation per file. Idempotent: " +
        "re-running skips files already imported. Never writes back to the " +
        "source .md files or changes Claude Code's native memory loading.",
      inputSchema: {
        workspace_id: z.string().optional(),
        project_dir: z.string(),
        claude_home: z.string().optional(),
      },
    },
    fwd("workspace.user-model-import-claude-memory"),
  );
}
