/**
 * Workspace KB MCP tool definitions — forwards POST /tools/workspace.kb-*
 * to ukar-core.
 *
 * Schemas mirror the request DTOs defined in CD-414. Zero business logic:
 * each handler is a thin callTool forward.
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

/** Number of tools registered by registerWorkspaceKBTools. */
export const WORKSPACE_KB_TOOL_COUNT = 10;

/** Registers all workspace.kb-* tools on `server`. */
export function registerWorkspaceKBTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "workspace.kb-add",
    {
      description:
        "Add a new draft KB entry capturing a problem and its solution for the workspace knowledge base.",
      inputSchema: {
        workspace_id: z.string(),
        problem: z.string(),
        failed_approaches: z
          .array(z.object({ description: z.string(), reason: z.string() }))
          .optional(),
        solution: z.string(),
        solution_context: z.string().optional(),
        rationale: z.string().optional(),
        tags: z.array(z.string()).optional(),
      },
    },
    fwd("workspace.kb-add"),
  );

  server.registerTool(
    "workspace.kb-publish",
    {
      description:
        "Publish a draft KB entry, making it searchable and indexing two RAG documents (problem + solution).",
      inputSchema: {
        workspace_id: z.string().optional(),
        kb_id: z.string(),
      },
    },
    fwd("workspace.kb-publish"),
  );

  server.registerTool(
    "workspace.kb-deprecate",
    {
      description:
        "Deprecate a published KB entry, removing it from RAG search results.",
      inputSchema: {
        workspace_id: z.string().optional(),
        kb_id: z.string(),
      },
    },
    fwd("workspace.kb-deprecate"),
  );

  server.registerTool(
    "workspace.kb-get",
    {
      description: "Retrieve a single KB entry by its ID.",
      inputSchema: {
        workspace_id: z.string().optional(),
        kb_id: z.string(),
      },
    },
    fwd("workspace.kb-get"),
  );

  server.registerTool(
    "workspace.kb-list",
    {
      description:
        "List KB entries for a workspace, optionally filtered by status and/or tags.",
      inputSchema: {
        workspace_id: z.string(),
        status: z.enum(["draft", "published", "deprecated"]).optional(),
        tags: z.array(z.string()).optional(),
      },
    },
    fwd("workspace.kb-list"),
  );

  server.registerTool(
    "workspace.kb-update",
    {
      description:
        "Update mutable fields on a draft or published KB entry (CD-KB-TIP-CRUD). Edit published knowledge in place instead of the destructive deprecate-and-re-add workaround. A published edit re-indexes RAG so search reflects it. Merge semantics: omitted fields keep their current value, only supplied fields change. Returns 422 for a deprecated (retired) entry.",
      inputSchema: {
        workspace_id: z.string().optional(),
        kb_id: z.string(),
        problem: z.string().optional(),
        failed_approaches: z
          .array(z.object({ description: z.string(), reason: z.string() }))
          .optional(),
        solution: z.string().optional(),
        solution_context: z.string().optional(),
        rationale: z.string().optional(),
        tags: z.array(z.string()).optional(),
      },
    },
    fwd("workspace.kb-update"),
  );

  server.registerTool(
    "workspace.kb-delete",
    {
      description:
        "Delete a KB entry and remove its RAG documents from the vector store.",
      inputSchema: {
        workspace_id: z.string().optional(),
        kb_id: z.string(),
      },
    },
    fwd("workspace.kb-delete"),
  );

  server.registerTool(
    "workspace.kb-search",
    {
      description:
        "Hybrid search (FTS + semantic RAG) over published KB entries in a workspace. " +
        "Optional tags scopes results to entries carrying every tag listed (e.g. [\"adhoc\"]) — " +
        "the underlying search is oversampled to compensate, so scoping does not starve recall.",
      inputSchema: {
        workspace_id: z.string(),
        query: z.string(),
        k: z.number().int().optional(),
        tags: z.array(z.string()).optional(),
      },
    },
    fwd("workspace.kb-search"),
  );

  server.registerTool(
    "workspace.kb-session-load",
    {
      description:
        "Load the top-k published KB entries as a markdown context block, suitable for LLM injection.",
      inputSchema: {
        workspace_id: z.string(),
        k: z.number().int().optional(),
      },
    },
    fwd("workspace.kb-session-load"),
  );

  server.registerTool(
    "workspace.kb-oracle-escalate",
    {
      description:
        "Escalate a published KB entry into a real oracle guide. It writes docs/oracle-guides/<slug>.md. It indexes the guide in the oracle RAG namespace. It stamps oracle_guide_path on the KB entry. It creates an ESCALATED_TO semantic link. Requires the entry to be published, NOT flagged needs_review, and past the escalation gate (confidence>=0.80, success_count>=2) — 422 otherwise. Re-escalating after the guide file was deleted on disk clears the stale path and proceeds. Escalating an entry whose guide file still exists returns 409 already_escalated. This is the SOLE path that writes a guide from a KB entry. kanban.sprint-close only surfaces qualifying candidates via a human question (qa_ask). It never calls this tool automatically.",
      inputSchema: {
        kb_id: z.string(),
        workspace_id: z.string(),
      },
    },
    fwd("workspace.kb-oracle-escalate"),
  );
}
