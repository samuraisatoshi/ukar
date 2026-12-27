/**
 * Workspace core MCP tool definitions — forwards POST/GET /tools/workspace.*
 * to ukar-core. Extracted from kanban.ts in EP-070 W2b; registered under the
 * ukar-workspace profile. Zero business logic: each handler is a thin forward.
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


/** Number of workspace.* core tools registered. */
export const WORKSPACE_CORE_TOOL_COUNT = 17;

/** Registers all workspace.* core tools on `server`. */
export function registerWorkspaceCoreTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // Helper for GET endpoints — passes params as query string.
  const fwdGet =
    (tool: string) =>
    async (input: Record<string, string | undefined>): Promise<CallToolResult> => {
      const params: Record<string, string> = {};
      for (const [k, v] of Object.entries(input)) {
        if (v !== undefined) params[k] = v;
      }
      return toResult(await client.callToolGet(tool, params));
    };

  server.registerTool(
    "workspace.list",
    {
      description: "List all registered workspaces, optionally filtered by status.",
      inputSchema: { status: z.string().optional() },
    },
    fwdGet("workspace.list"),
  );
  server.registerTool(
    "workspace.resolve",
    {
      description: "Resolve a workspace_id from a keyword (name, id fragment, or alias). Use instead of workspace.list when the user has already named the workspace.",
      inputSchema: { q: z.string() },
    },
    fwdGet("workspace.resolve"),
  );
  server.registerTool(
    "workspace.info",
    {
      description: "Get detailed info for a workspace by id or directory path.",
      inputSchema: {
        id: z.string().optional(),
        directory: z.string().optional(),
      },
    },
    fwd("workspace.info"),
  );
  server.registerTool(
    "workspace.register",
    {
      description: "Register a new workspace.",
      inputSchema: {
        id: z.string(),
        name: z.string(),
        directory: z.string(),
        description: z.string().optional(),
        primaryLanguage: z.string().optional(),
        workspaceType: z.enum(["standalone", "orchestrator", "component"]).optional(),
        adoOrg: z.string().optional(),
        adoProject: z.string().optional(),
        adoRepoId: z.string().optional(),
        gitRoot: z.string().optional(),
        vaultRel: z.string().optional(),
        parentWorkspaceId: z
          .string()
          .optional()
          .describe(
            "Orchestrator this workspace belongs to. Required (via register or update) for workspaceType: component — must be an existing workspace of type orchestrator.",
          ),
      },
    },
    fwd("workspace.register"),
  );
  server.registerTool(
    "workspace.update",
    {
      description: "Update metadata or relocate directory for an existing workspace.",
      inputSchema: {
        id: z.string(),
        name: z.string().optional(),
        directory: z.string().optional(),
        description: z.string().optional(),
        primaryLanguage: z.string().optional(),
        techStack: z.array(z.string()).optional(),
        deployTarget: z.string().optional(),
        repoType: z.string().optional(),
        status: z.string().optional(),
        addTech: z.string().optional(),
        removeTech: z.string().optional(),
        workspaceType: z.enum(["standalone", "orchestrator", "component"]).optional(),
        adoOrg: z.string().optional(),
        adoProject: z.string().optional(),
        adoRepoId: z.string().optional(),
        gitRoot: z.string().optional(),
        vaultRel: z.string().optional(),
        parentWorkspaceId: z
          .string()
          .optional()
          .describe(
            "Orchestrator this workspace belongs to. Required for workspaceType: component — must be an existing workspace of type orchestrator.",
          ),
        card_policy: z
          .string()
          .optional()
          .describe(
            "Card policy version of the workspace: v1 (the previous card rules) or v2 (the new card rules). Absent changes nothing. Any other value is refused with HTTP 400.",
          ),
      },
    },
    fwd("workspace.update"),
  );
  server.registerTool(
    "workspace.relocate",
    {
      description:
        "Move a workspace root directory (and validate gitRoot) while preserving metadata, vaultRel, and language settings.",
      inputSchema: {
        id: z.string(),
        directory: z.string(),
        gitRoot: z.string().optional(),
      },
    },
    fwd("workspace.relocate"),
  );
  server.registerTool(
    "workspace.link",
    {
      description: "Manage dependency links between workspaces.",
      inputSchema: {
        action: z.string(),
        sourceId: z.string().optional(),
        targetId: z.string().optional(),
        depType: z.string().optional(),
      },
    },
    fwd("workspace.link"),
  );
  server.registerTool(
    "workspace.rename",
    {
      description: "Rename a workspace id.",
      inputSchema: { oldId: z.string(), newId: z.string() },
    },
    fwd("workspace.rename"),
  );
  server.registerTool(
    "workspace.set-env",
    {
      description: "Set an environment variable on a workspace.",
      inputSchema: { id: z.string(), key: z.string(), value: z.string() },
    },
    fwd("workspace.set-env"),
  );
  server.registerTool(
    "workspace.unset-env",
    {
      description: "Remove an environment variable from a workspace.",
      inputSchema: { id: z.string(), key: z.string() },
    },
    fwd("workspace.unset-env"),
  );
  server.registerTool(
    "workspace.get-context",
    {
      description: "Retrieve the stored context blob for a workspace.",
      inputSchema: { workspace_id: z.string() },
    },
    async (input: Record<string, unknown>): Promise<CallToolResult> => {
      const { workspace_id, ...rest } = input;
      return toResult(await client.callTool("workspace.get-context", { id: workspace_id, ...rest }));
    },
  );
  server.registerTool(
    "workspace.set-context",
    {
      description: "Persist a context blob for a workspace. workspace_id selects the target; context is an optional key-value map.",
      inputSchema: { workspace_id: z.string(), context: z.record(z.string(), z.any()).optional() },
    },
    async (input: Record<string, unknown>): Promise<CallToolResult> => {
      const { workspace_id, ...rest } = input;
      return toResult(await client.callTool("workspace.set-context", { id: workspace_id, ...rest }));
    },
  );
  server.registerTool(
    "workspace.cloud-project-add",
    {
      description: "Associate a cloud project with a workspace.",
      inputSchema: {
        workspaceId: z.string(),
        projectId: z.string(),
        provider: z.string(),
        env: z.string(),
        isDefault: z.boolean().optional(),
      },
    },
    fwd("workspace.cloud-project-add"),
  );
  server.registerTool(
    "workspace.cloud-project-remove",
    {
      description: "Remove a cloud project association from a workspace.",
      inputSchema: {
        workspaceId: z.string(),
        projectId: z.string(),
        env: z.string(),
      },
    },
    fwd("workspace.cloud-project-remove"),
  );
  server.registerTool(
    "workspace.external-path-add",
    {
      description: "Register an approved external filesystem path (outside the workspace directory) that file/vault tools may read and edit, e.g. /tmp logs written by system_bash/pty_session-*.",
      inputSchema: {
        workspaceId: z.string(),
        path: z.string(),
        reason: z.string().optional(),
      },
    },
    fwd("workspace.external-path-add"),
  );
  server.registerTool(
    "workspace.external-path-remove",
    {
      description: "Revoke a previously-approved external filesystem path from a workspace.",
      inputSchema: {
        workspaceId: z.string(),
        path: z.string(),
      },
    },
    fwd("workspace.external-path-remove"),
  );

  server.registerTool(
    "workspace.set-active-env",
    {
      description: "Set the active environment for a workspace.",
      inputSchema: {
        id: z.string(),
        env: z.string(),
      },
    },
    fwd("workspace.set-active-env"),
  );
  server.registerTool(
    "workspace.delete",
    {
      description:
        "Permanently delete a workspace (irreversible — use workspace.update status=archived instead unless you are sure). Blocked by default when the workspace has dependents (cards, epics, sprints, etc.); force=true deletes anyway, leaving dependents orphaned. confirm=true is always required.",
      inputSchema: {
        id: z.string(),
        force: z.boolean().optional(),
        confirm: z.boolean(),
      },
    },
    fwd("workspace.delete"),
  );
  server.registerTool(
    "workspace.export",
    {
      description:
        "Export a workspace (PostgreSQL tables as NDJSON and vault files) into a verified Tipiti archive (.tipiti).",
      inputSchema: {
        workspace_id: z.string(),
        output_path: z.string(),
        profile: z.enum(["fast", "balanced", "max-stream", "archival"]).optional(),
        recipient: z.string().optional(),
        passphrase_file: z.string().optional(),
        include_secrets: z.boolean().optional(),
        include_embeddings: z.boolean().optional(),
      },
    },
    fwd("workspace.export"),
  );
  server.registerTool(
    "workspace.import",
    {
      description:
        "Import a Tipiti workspace bundle directly over a read-only loopback NFSv3 mount with zero disk extraction.",
      inputSchema: {
        archive_path: z.string(),
        target_dir: z.string(),
        target_workspace_id: z.string().optional(),
        target_git_root: z.string().optional(),
        conflict_policy: z.enum(["fail", "rename"]).optional(),
        identity: z.string().optional(),
        passphrase_file: z.string().optional(),
        buffer_size: z.string().optional(),
        overwrite_vault: z.boolean().optional(),
      },
    },
    fwd("workspace.import"),
  );
}
