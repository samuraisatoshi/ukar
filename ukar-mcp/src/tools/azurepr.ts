/**
 * Azure DevOps pull request + comment MCP tools (EP-042 W2).
 *
 * Tools (10):
 *   azure-pr-create     — open a pull request (source/target branch, title, description)
 *   azure-pr-get        — fetch a single pull request by ID
 *   azure-pr-list       — list pull requests with optional filters
 *   azure-pr-update     — update mutable PR fields (title/description/draft/status)
 *   azure-pr-merge      — complete a PR with a merge strategy (squash/merge/rebase)
 *   azure-pr-abandon    — close a PR without merging
 *   azure-comment-add     — add a comment thread to a PR
 *   azure-comment-list    — list comment threads on a PR
 *   azure-comment-resolve — set a thread's resolution status
 *   azure-comment-delete  — delete a single comment from a thread
 *
 * Thin HTTP forwarders over ukar-core; no business logic. The ADO PAT is resolved
 * server-side from the credential store and never crosses this layer.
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

/** Number of tools registered by registerAzurePRTools. */
export const AZUREPR_TOOL_COUNT = 11;

const repo = {
  project_id: z.string().describe("Azure DevOps project name or ID"),
  repository_id: z.string().describe("Git repository name or ID"),
};

const wsCtx = {
  workspace_id: z
    .string()
    .optional()
    .describe("Workspace ID — resolves ADO project/repo from workspace record and enforces GitGuard invariants"),
  session_id: z
    .string()
    .optional()
    .describe("Context session ID — used to look up session.git_workspace_id as a workspace resolution fallback"),
};
/** Registers Azure DevOps PR + comment tools on `server`. */
export function registerAzurePRTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "azure-pr-create",
    {
      description:
        "Open a new Azure DevOps pull request from source_branch into target_branch.",
      inputSchema: {
        ...repo,
        ...wsCtx,
        title: z.string().describe("PR title"),
        source_branch: z.string().describe("Source branch (without refs/heads/)"),
        target_branch: z.string().describe("Target branch (without refs/heads/)"),
        description: z.string().optional().describe("PR description (markdown)"),
        is_draft: z.boolean().optional().describe("Open as draft PR"),
        reviewer_ids: z.array(z.string()).optional().describe("Reviewer identity IDs"),
      },
    },
    fwd("azure-pr-create"),
  );

  server.registerTool(
    "azure-pr-get",
    {
      description: "Fetch a single Azure DevOps pull request by numeric ID.",
      inputSchema: { ...repo, pr_id: z.number().int().describe("Pull request ID") },
    },
    fwd("azure-pr-get"),
  );

  server.registerTool(
    "azure-pr-list",
    {
      description:
        "List pull requests in a repository. Optional filters: status (draft|active|abandoned|completed), branches, author, reviewer, pagination.",
      inputSchema: {
        ...repo,
        ...wsCtx,
        status: z.enum(["draft", "active", "abandoned", "completed"]).optional(),
        source_branch: z.string().optional(),
        target_branch: z.string().optional(),
        author_id: z.string().optional(),
        reviewer_id: z.string().optional(),
        top: z.number().int().optional().describe("Max results"),
        skip: z.number().int().optional().describe("Pagination offset"),
      },
    },
    fwd("azure-pr-list"),
  );

  server.registerTool(
    "azure-pr-update",
    {
      description:
        "Update mutable fields of a pull request. Only supplied fields change; at least one is required.",
      inputSchema: {
        ...repo,
        ...wsCtx,
        pr_id: z.number().int(),
        title: z.string().optional(),
        description: z.string().optional(),
        is_draft: z.boolean().optional(),
        status: z.enum(["draft", "active", "abandoned", "completed"]).optional(),
      },
    },
    fwd("azure-pr-update"),
  );

  server.registerTool(
    "azure-pr-merge",
    {
      description:
        "Complete (merge) a pull request. merge_strategy defaults to squash; valid: squash | noFastForward | rebase | rebaseMerge.",
      inputSchema: {
        ...repo,
        ...wsCtx,
        pr_id: z.number().int(),
        merge_strategy: z
          .enum(["squash", "noFastForward", "rebase", "rebaseMerge"])
          .optional(),
        merge_commit_message: z.string().optional(),
        delete_source_branch: z.boolean().optional(),
      },
    },
    fwd("azure-pr-merge"),
  );

  server.registerTool(
    "azure-pr-abandon",
    {
      description: "Abandon (close without merging) a pull request.",
      inputSchema: { ...repo, ...wsCtx, pr_id: z.number().int() },
    },
    fwd("azure-pr-abandon"),
  );

  server.registerTool(
    "azure-comment-add",
    {
      description: "Add a new comment thread to a pull request.",
      inputSchema: {
        ...repo,
        pr_id: z.number().int(),
        content: z.string().describe("Comment body"),
      },
    },
    fwd("azure-comment-add"),
  );

  server.registerTool(
    "azure-comment-list",
    {
      description: "List all comment threads on a pull request.",
      inputSchema: { ...repo, pr_id: z.number().int() },
    },
    fwd("azure-comment-list"),
  );

  server.registerTool(
    "azure-comment-resolve",
    {
      description:
        "Set a comment thread's resolution status. status defaults to fixed; valid: active | fixed | wont_fix | closed | by_design | pending.",
      inputSchema: {
        ...repo,
        pr_id: z.number().int(),
        thread_id: z.number().int(),
        status: z
          .enum(["active", "fixed", "wont_fix", "closed", "by_design", "pending"])
          .optional(),
      },
    },
    fwd("azure-comment-resolve"),
  );

  server.registerTool(
    "azure-comment-delete",
    {
      description: "Delete a single comment from a thread on a pull request.",
      inputSchema: {
        ...repo,
        pr_id: z.number().int(),
        thread_id: z.number().int(),
        comment_id: z.number().int(),
      },
    },
    fwd("azure-comment-delete"),
  );

  server.registerTool(
    "azure-pr-approve",
    {
      description:
        "Set a reviewer's vote on a pull request. vote defaults to approved. Valid: approved | approved-with-suggestions | waiting | rejected | reset.",
      inputSchema: {
        ...repo,
        ...wsCtx,
        pr_id: z.number().int().describe("Pull request ID"),
        reviewer_id: z.string().describe("Reviewer identity ID or email (uniqueName)"),
        vote: z
          .enum(["approved", "approved-with-suggestions", "waiting", "rejected", "reset"])
          .optional()
          .describe("Review vote; defaults to approved"),
      },
    },
    fwd("azure-pr-approve"),
  );
}
