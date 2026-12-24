// Release governance and gated GitHub MCP tools (CD-RELGOV-02, CD-RELGOV-03).

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerReleaseGovTools. */
export const RELEASEGOV_TOOL_COUNT = 6;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export function registerReleaseGovTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: Record<string, unknown>): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input));

  server.registerTool(
    "release.preflight",
    {
      description:
        "Run deterministic leak, branch, security surface, and stack checks for a workspace commit range. Returns a PASS or BLOCKED receipt without secret values.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
        branch: z.string().optional().describe("Target branch name"),
        base_ref: z.string().optional().describe("Base commit or ref for range diff scan"),
        head_ref: z.string().optional().describe("Head commit or ref (default HEAD)"),
        force_push: z.boolean().optional().describe("True when checking a force push request"),
        require_stack_verify: z.boolean().optional().describe("Override policy requirement for stack verification"),
      },
    },
    fwd("release.preflight"),
  );

  server.registerTool(
    "release.policy-check",
    {
      description:
        "Read and check the workspace release policy file (.ukar/release-policy.yaml), or return the default policy if the file is absent.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
      },
    },
    fwd("release.policy-check"),
  );

  server.registerTool(
    "release.push",
    {
      description:
        "Run release preflight in ukar-core and push commits only when preflight returns PASS. Returns HTTP 422 with the receipt when blocked.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
        remote: z.string().optional().describe("Git remote name (default origin)"),
        branch: z.string().optional().describe("Target branch name"),
        base_ref: z.string().optional().describe("Base commit or ref for range diff scan"),
        head_ref: z.string().optional().describe("Head commit or ref (default HEAD)"),
        tags: z.boolean().optional().describe("Push annotated tags with --follow-tags"),
        force_push: z.boolean().optional().describe("Refused by default release policy"),
        dry_run: z.boolean().optional().describe("Simulate push without remote updates"),
        require_stack_verify: z.boolean().optional().describe("Override stack verification requirement"),
      },
    },
    fwd("release.push"),
  );

  server.registerTool(
    "github.pr-create",
    {
      description:
        "Run release preflight in ukar-core and open a GitHub pull request only when preflight returns PASS.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
        title: z.string().min(1).describe("Pull request title"),
        body: z.string().optional().describe("Pull request description"),
        base_branch: z.string().optional().describe("Target base branch (default main)"),
        head_ref: z.string().optional().describe("Head commit or ref (default HEAD)"),
        draft: z.boolean().optional().describe("Open as a draft pull request"),
        dry_run: z.boolean().optional().describe("Return planned command without calling GitHub"),
        require_stack_verify: z.boolean().optional().describe("Override stack verification requirement"),
      },
    },
    fwd("github.pr-create"),
  );

  server.registerTool(
    "github.pr-merge",
    {
      description:
        "Run release preflight in ukar-core and merge a GitHub pull request only when preflight returns PASS.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
        number: z.number().int().positive().describe("Pull request number"),
        strategy: z.enum(["merge", "squash", "rebase"]).optional().describe("Merge method (default merge)"),
        base_branch: z.string().optional().describe("Base ref for range scan"),
        head_ref: z.string().optional().describe("Head commit or ref (default HEAD)"),
        delete_branch: z.boolean().optional().describe("Delete head branch after merge"),
        dry_run: z.boolean().optional().describe("Return planned command without calling GitHub"),
        require_stack_verify: z.boolean().optional().describe("Override stack verification requirement"),
      },
    },
    fwd("github.pr-merge"),
  );

  server.registerTool(
    "github.repo-harden",
    {
      description:
        "Check or apply GitHub branch rulesets and local pre-push hook setup without changing repository visibility.",
      inputSchema: {
        workspace_id: z.string().min(1).describe("Target workspace ID"),
        mode: z.enum(["audit", "apply"]).optional().describe("Mode: audit (default) or apply"),
        required_checks: z.array(z.string()).optional().describe("Required status check names"),
        install_hook: z.boolean().optional().describe("Install or activate local pre-push hook in apply mode"),
      },
    },
    fwd("github.repo-harden"),
  );
}
